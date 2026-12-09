// Package ftpd serves the movie library read-only over FTP for VLC.
// FTP is plaintext: it is meant for the LAN and the Tailscale tailnet (WireGuard-encrypted), never the open internet.
package ftpd

import (
	"crypto/tls"
	"errors"
	"log"
	"strings"

	ftpserver "github.com/fclairamb/ftpserverlib"

	"m30cloud/internal/access"
	"m30cloud/internal/auth"
)

type Driver struct {
	Addr      string
	PasvStart int
	PasvEnd   int
	PublicIP  string // IP put in PASV replies; behind Tailscale userspace mode the control conn looks like 127.0.0.1
	Root      string
	Auth      *auth.Service
	Acc       *access.Service
}

func (d *Driver) GetSettings() (*ftpserver.Settings, error) {
	return &ftpserver.Settings{
		ListenAddr:               d.Addr,
		Banner:                   "M30 Cloud",
		PassiveTransferPortRange: &ftpserver.PortRange{Start: d.PasvStart, End: d.PasvEnd},
		PublicHost:               d.PublicIP, // empty = the control connection's local address
		DisableActiveMode:        true,       // active mode makes the server dial out to arbitrary ports
		IdleTimeout:              900,
	}, nil
}

func (d *Driver) ClientConnected(cc ftpserver.ClientContext) (string, error) {
	return "M30 Cloud movies", nil
}

// Logged so a failing client (VLC on a TV) shows how far it got: login, listing, or transfer.
func (d *Driver) ClientDisconnected(cc ftpserver.ClientContext) {
	log.Printf("ftp: session %d (%s) closed, last command %q", cc.ID(), cc.GetClientVersion(), cc.GetLastCommand())
}

func (d *Driver) AuthUser(cc ftpserver.ClientContext, user, pass string) (ftpserver.ClientDriver, error) {
	ip := auth.PeerKey(cc.RemoteAddr().String())
	u := d.Auth.BasicLimited(ip, user, pass)
	if u == nil {
		// Length and edge spaces only, never the password: tells "client sent nothing/garbled" from "wrong password".
		log.Printf("ftp: session %d: login failed for %q from %s (password length %d, edge spaces %t)", cc.ID(), user, ip,
			len(pass), strings.TrimSpace(pass) != pass)
		return nil, errors.New("bad credentials")
	}
	return d.Acc.Fs(u, d.Root), nil // read-only, and only the folders this user was granted
}

func (d *Driver) GetTLSConfig() (*tls.Config, error) { return nil, errors.New("TLS not configured") }

// Run blocks serving FTP; errors are logged, not fatal, so the web app keeps working.
func (d *Driver) Run() {
	srv := ftpserver.NewFtpServer(d)
	if err := srv.ListenAndServe(); err != nil {
		log.Printf("ftp: %v", err)
	}
}
