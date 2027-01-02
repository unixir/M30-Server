// Command m30cloud is the whole home server: web UI + API, WebDAV, FTP and the torrent engine.
package main

import (
	"context"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/net/webdav"

	"m30cloud/internal/access"
	"m30cloud/internal/activity"
	"m30cloud/internal/auth"
	"m30cloud/internal/career"
	"m30cloud/internal/code"
	"m30cloud/internal/drive"
	"m30cloud/internal/ftpd"
	"m30cloud/internal/jobhunter"
	"m30cloud/internal/localai"
	"m30cloud/internal/media"
	"m30cloud/internal/photos"
	"m30cloud/internal/pycoach"
	"m30cloud/internal/stocks"
	"m30cloud/internal/store"
	"m30cloud/internal/sysinfo"
	"m30cloud/internal/torrent"
	"m30cloud/internal/usage"
	"m30cloud/internal/webui"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil {
		return v
	}
	return def
}

func envFloat(key string, def float64) float64 {
	if v, err := strconv.ParseFloat(os.Getenv(key), 64); err == nil {
		return v
	}
	return def
}

func main() {
	data := env("M30_DATA", "/data")
	movies := env("M30_MOVIES", filepath.Join(data, "movies")) // inside a user's drive/ to browse it in Drive
	for _, d := range []string{data, movies, filepath.Join(data, "cache")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			log.Fatal(err)
		}
	}
	db, err := store.Open(filepath.Join(data, "m30cloud.db"))
	if err != nil {
		log.Fatal(err)
	}
	streamKey, err := store.Secret(db, "stream_key")
	if err != nil {
		log.Fatal(err)
	}

	ph := photos.New(db, data)
	au := &auth.Service{DB: db, OnUser: func(name string) { drive.MakeHome(data, name) }}
	ph.CheckPassword = au.CheckPassword
	dr := &drive.Handler{Data: data, OnChange: func(_, rel string) {
		if strings.HasPrefix(rel, "photos/") {
			ph.Trigger()
		}
	}}
	acc := &access.Service{DB: db, Root: movies}
	md := &media.Service{Root: movies, Cache: filepath.Join(data, "cache", "posters"), Secret: streamKey, DB: db, Auth: au, Acc: acc}
	tm := &torrent.Manager{DB: db, Cfg: torrent.Config{
		Incoming:   filepath.Join(movies, "incoming"),
		Movies:     movies,
		MaxActive:  envInt("M30_MAX_ACTIVE_TORRENTS", 2),
		MinFreeGB:  envFloat("M30_MIN_FREE_GB", 5),
		DownKBps:   envInt("M30_DOWN_KBPS", 0),
		UpKBps:     envInt("M30_UP_KBPS", 0),
		ListenPort: envInt("M30_TORRENT_PORT", 42069),
		FreeBytes: func(d string) (uint64, error) {
			_, free, err := sysinfo.Disk(d)
			return free, err
		},
	}}
	if err := tm.Start(); err != nil {
		log.Fatalf("torrent: %v", err)
	}
	defer tm.Close()
	si := &sysinfo.Service{Data: data, Sysfs: env("M30_SYSFS", "/sys"), Proc: "/proc", Free: sysinfo.Disk}

	mux := http.NewServeMux()
	au.Routes(mux)
	noGuest := func(h http.Handler) http.Handler { return au.Require(auth.NoGuest(h)) } // guests only get movies
	dr.Routes(mux, noGuest)
	ph.Routes(mux, noGuest)
	md.Routes(mux, au.Require)
	acc.Routes(mux, au.Require)
	jh := &jobhunter.Service{Dir: os.Getenv("M30_JOBHUNTER_DIR"), US1: os.Getenv("M30_LOCALAI_URL")}
	jh.Routes(mux, au.Require) // admin panel for the job hunter daemon, off if unset
	tm.Routes(mux, noGuest)
	us1Dir, jhDir := filepath.Join(data, "us1"), os.Getenv("M30_JOBHUNTER_DIR")
	st := &stocks.Service{DB: db, Work: filepath.Join(data, "stocks-work"), JobHunterDir: jhDir, US1: os.Getenv("M30_LOCALAI_URL"), US1Dir: us1Dir, Mini: os.Getenv("M30_LOCALAI_MINI_URL"), MiniKey: os.Getenv("M30_LOCALAI_MINI_KEY")} // admin-only stock analyst
	st.Routes(mux, au.Require)
	jh.Claude = st.AskClaude
	// UniSense-1 (US-1): chat with the LLM on the owner's PC, relayed over the home Wi-Fi (admin-only, off if unset).
	// Improve has Claude review what US-1 did for each app since last time, grade it and rewrite its instructions.
	// Career coach: a study plan, 10 daily questions and a chat for moving into a full-stack .NET job (admin-only).
	cr := &career.Service{Dir: filepath.Join(data, "career"), US1: os.Getenv("M30_LOCALAI_URL"), US1Dir: us1Dir, Mini: os.Getenv("M30_LOCALAI_MINI_URL"), MiniKey: os.Getenv("M30_LOCALAI_MINI_KEY"), Claude: st.AskClaude,
		ToolDir: env("M30_TOOLS_DIR", filepath.Join(data, "tools"))} // the phone: /var/lib/m30cloud (m30-start)
	cr.Routes(mux, au.Require)
	(&pycoach.Service{Dir: filepath.Join(data, "pycoach")}).Routes(mux, au.Require) // the Python course (admin-only)
	imp := &localai.Improver{Dir: us1Dir, Samples: map[string]string{"stocks": filepath.Join(us1Dir, "samples-stocks.json")}, Claude: st.AskClaude,
		Work:     map[string]string{"stocks": filepath.Join(us1Dir, "work-stocks.json"), "career": filepath.Join(us1Dir, "work-career.json"), "chat": filepath.Join(us1Dir, "work-chat.json")},
		MiniWork: map[string]string{"stocks": filepath.Join(us1Dir, "work-stocks-mini.json"), "career": filepath.Join(us1Dir, "work-career-mini.json"), "chat": filepath.Join(us1Dir, "work-chat-mini.json")}}
	if jhDir != "" { // the job hunter daemon keeps its examples and reads its instructions in its own folder
		imp.Samples["jobs"], imp.JobsGuide = filepath.Join(jhDir, "us1-samples.json"), filepath.Join(jhDir, "us1-guide.txt")
		imp.Work["jobs"] = filepath.Join(jhDir, "us1-work.json")
		cr.ResumeFile = filepath.Join(jhDir, "resume.json") // the coach starts from what the resume says they know
	}
	var miniPower *localai.MiniPower // US-1 Mini's on/off switch in Settings; its files are in the models folder shared with Android
	if os.Getenv("M30_LOCALAI_MINI_URL") != "" {
		miniPower = &localai.MiniPower{Dir: env("M30_LOCALAI_MINI_DIR", "/srv/models"), URL: os.Getenv("M30_LOCALAI_MINI_URL"), Key: os.Getenv("M30_LOCALAI_MINI_KEY")}
	}
	// Code: .NET and Python projects written in the app, built and run in the sandbox, with Claude agents (admin-only).
	_, port, _ := net.SplitHostPort(env("M30_ADDR", ":8080"))
	cs := &code.Service{Dir: filepath.Join(data, "code"), Work: env("M30_TOOLS_DIR", filepath.Join(data, "tools")), Self: "http://127.0.0.1:" + port,
		Claude: func() (string, string, error) { return stocks.ClaudeCLI(jhDir) }}
	// shortcut: Claude only for now (the owner's choice); code.Model takes the local models (US-1, Mini) when wanted.
	cs.Routes(mux, au.Require)
	limits := &localai.Limits{File: filepath.Join(us1Dir, "limit.json")} // how much of the PC / this phone the local models may use
	var pcPower *localai.PCPower                                         // Settings' switches for the PC's models; D:\LLM\helper.key on the PC is a copy of this key
	if k, err := localai.PCKey(filepath.Join(us1Dir, "pc-helper.key")); err != nil {
		log.Printf("localai: no switches for the PC's models: %v", err)
	} else {
		pcPower = &localai.PCPower{Key: k}
	}
	chats := &localai.Chats{Dir: filepath.Join(us1Dir, "chats"), Work: imp.Work["chat"], MiniWork: imp.MiniWork["chat"]}
	(&localai.Service{PCPower: pcPower, Limits: limits, Upstream: os.Getenv("M30_LOCALAI_URL"), PC: env("M30_LOCALAI_PC", "your PC"), Mini: os.Getenv("M30_LOCALAI_MINI_URL"), MiniKey: os.Getenv("M30_LOCALAI_MINI_KEY"), Power: miniPower, Improve: imp, Chats: chats}).Routes(mux, au.Require)
	si.Routes(mux, noGuest)
	// What the page watches to notify the owner when a background task finishes while they are on another page.
	var act activity.Registry
	act.Add("stocks", "Stocks", "Stocks: the analysis is ready", "/stocks", true, st.Busy)
	act.Add("career", "Career", "Career: your coach finished", "/career", true, cr.Busy)
	act.Add("jobs", "Job Hunter", "Job Hunter: the search finished", "/jobs", true, jh.Busy)
	act.Add("improve", "Improve", "Your models finished improving", "/", true, imp.Busy)
	act.Add("code", "Code agent", "Code: the agent finished", "/code", true, cs.AgentBusy)
	act.Add("chat", "UniSense-1", "UniSense-1 finished its answer", "/ai", true, chats.Busy)
	act.Add("torrents", "Downloads", "A download finished", "/torrents", false, tm.Busy)
	act.AddOwn("grid", "Video grid", "Your video grid is finished", "/photos", false, ph.GridBusy)
	act.Routes(mux, au.Require)
	usage.Open(filepath.Join(data, "usage.json")) // AI tokens per day and model, shown in Settings
	usage.Routes(mux, au.Require, jhDir)
	stocks.TokenRoutes(mux, au.Require, jhDir)
	mux.Handle("/dav/", davHandler(data, movies, au, acc, ph))
	// Runs a query: with one DB connection, a stuck connection freezes logins while static pages still load.
	// m30-start restarts the app when this fails.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		var one int
		if err := db.QueryRowContext(ctx, `SELECT 1`).Scan(&one); err != nil {
			http.Error(w, "database stuck: "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok"))
	})
	mux.Handle("/", webui.Handler())

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go ph.Run(ctx)
	go st.Start(ctx)
	if miniPower != nil && os.Getenv("M30_LOCALAI_URL") != "" { // Routes registers Mini only when US-1's URL is set
		go miniPower.Watch(ctx)
		go miniPower.Throttle(ctx, limits)
	}
	go (&ftpd.Driver{
		Addr: env("M30_FTP_ADDR", ":2121"), PasvStart: envInt("M30_FTP_PASV_START", 30000),
		PasvEnd: envInt("M30_FTP_PASV_END", 30009), PublicIP: os.Getenv("M30_FTP_PUBLIC_IP"), Root: movies, Auth: au, Acc: acc,
	}).Run()

	srv := &http.Server{
		Addr:              env("M30_ADDR", ":8080"),
		Handler:           securityHeaders(mux),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		// No Read/WriteTimeout: uploads and movie streams legitimately run for hours.
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	log.Printf("m30cloud listening on %s (data %s)", srv.Addr, data)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "SAMEORIGIN") // the Drive previews PDFs in a same-origin iframe
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' blob: data:; media-src 'self' blob:; "+
			"style-src 'self' 'unsafe-inline'; frame-ancestors 'self'; base-uri 'self'; form-action 'self'")
		next.ServeHTTP(w, r)
	})
}

// davHandler exposes each user's home folder over WebDAV (Basic auth) for phone backup apps:
// /dav/photos/ is where PhotoSync / FolderSync upload. /dav/movies/ is the movie library, read-only and
// limited to the folders the user was granted (the only part guests may use).
func davHandler(data, movies string, au *auth.Service, acc *access.Service, ph *photos.Service) http.Handler {
	var mu sync.Mutex
	locks := map[string]webdav.LockSystem{}
	movieLocks := webdav.NewMemLS()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, pass, ok := r.BasicAuth()
		var u *auth.User
		if ok {
			u = au.BasicLimited(auth.ClientIP(r), name, pass)
		}
		if u == nil {
			w.Header().Set("WWW-Authenticate", `Basic realm="M30 Cloud", charset="UTF-8"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/dav/movies" || strings.HasPrefix(r.URL.Path, "/dav/movies/") {
			(&webdav.Handler{Prefix: "/dav/movies", FileSystem: acc.Dav(u, movies), LockSystem: movieLocks}).ServeHTTP(w, r)
			return
		}
		if u.Guest {
			http.Error(w, "guest accounts only have /dav/movies/", http.StatusForbidden)
			return
		}
		mu.Lock()
		ls := locks[u.Name]
		if ls == nil {
			ls = webdav.NewMemLS()
			locks[u.Name] = ls
		}
		mu.Unlock()
		h := &webdav.Handler{
			Prefix:     "/dav",
			FileSystem: webdav.Dir(drive.Home(data, u.Name)),
			LockSystem: ls,
			Logger: func(r *http.Request, err error) {
				if err == nil && (r.Method == "PUT" || r.Method == "MOVE" || r.Method == "DELETE") {
					ph.Trigger()
				}
			},
		}
		h.ServeHTTP(w, r)
	})
}
