Copy of github.com/fclairamb/ftpserverlib v0.34.0 (MIT, see license.txt), wired in with a `replace`
in server/go.mod. Only change: handle_auth.go no longer disconnects after a failed PASS, so VLC can
retry the login on the same connection with the password from its dialog. Tests were not copied.
