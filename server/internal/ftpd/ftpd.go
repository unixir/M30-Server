// Package ftpd serves the movie library read-only over FTP for VLC.
// FTP is plaintext: it is meant for the LAN and the Tailscale tailnet (WireGuard-encrypted), never the open internet.
package ftpd

import (
	"crypto/tls"
	"errors"
	"log"
	"net"

	ftpserver "github.com/fclairamb/ftpserverlib"
	"github.com/spf13/afero"

	"m30cloud/internal/auth"
)

type Driver struct {
	Addr      string
	PasvStart int
	PasvEnd   int
	Root      string
	Auth      *auth.Service
}

func (d *Driver) GetSettings() (*ftpserver.Settings, error) {
	return &ftpserver.Settings{
		ListenAddr:               d.Addr,
		Banner:                   "M30 Cloud",
		PassiveTransferPortRange: &ftpserver.PortRange{Start: d.PasvStart, End: d.PasvEnd},
		DisableActiveMode:        true, // active mode makes the server dial out to arbitrary ports
		IdleTimeout:              900,
	}, nil
}

func (d *Driver) ClientConnected(cc ftpserver.ClientContext) (string, error) { return "M30 Cloud movies", nil }
func (d *Driver) ClientDisconnected(cc ftpserver.ClientContext)              {}

func (d *Driver) AuthUser(cc ftpserver.ClientContext, user, pass string) (ftpserver.ClientDriver, error) {
	ip, _, _ := net.SplitHostPort(cc.RemoteAddr().String())
	if d.Auth.BasicLimited(ip, user, pass) == nil {
		return nil, errors.New("bad credentials")
	}
	return afero.NewReadOnlyFs(afero.NewBasePathFs(afero.NewOsFs(), d.Root)), nil
}

func (d *Driver) GetTLSConfig() (*tls.Config, error) { return nil, errors.New("TLS not configured") }

// Run blocks serving FTP; errors are logged, not fatal, so the web app keeps working.
func (d *Driver) Run() {
	srv := ftpserver.NewFtpServer(d)
	if err := srv.ListenAndServe(); err != nil {
		log.Printf("ftp: %v", err)
	}
}
