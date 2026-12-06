// Package cli implements the trumfctl command line.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/langtind/ctlkit"
	"github.com/langtind/ctlkit/keystore"
	"github.com/langtind/ctlkit/session"

	"github.com/langtind/trumfctl/internal/trumf"
)

const (
	// Name is the program name. A rename also touches the module path, the
	// skill directory with its embed line in skill_embed.go, and the docs.
	Name = "trumfctl"

	summary = "read your Trumf purchases and receipts from KIWI, MENY, SPAR and Joker, line by line"
)

// App holds what the commands work with. Tests replace the fields to point
// trumfctl at a fake service and at a keyring in memory.
type App struct {
	Client *trumf.Client
	// Session holds the login and renews it.
	Session *session.Manager
	Getenv  func(string) string
	// Now is the clock, and Zone the time zone that times are shown in.
	Now  func() time.Time
	Zone *time.Location
}

// New returns trumfctl as it runs for real.
func New(build ctlkit.Build, skill fs.FS) *ctlkit.Program {
	app := &App{
		Client:  trumf.NewClient(),
		Session: &session.Manager{Store: keystore.Keyring(Name, "token"), LockPath: session.LockFile(Name)},
		Getenv:  os.Getenv,
		Now:     time.Now,
		Zone:    time.Local,
	}
	return app.program(build, skill)
}

func (a *App) program(build ctlkit.Build, skill fs.FS) *ctlkit.Program {
	p := ctlkit.New(Name, summary, build)
	p.URL = "https://github.com/langtind/" + Name
	p.Skill = skill
	p.Commands = a.commands()
	p.Hint = hint
	a.Client.UserAgent = p.UserAgent()
	a.Session.RenewFrom = a.Client.RenewSession
	a.Session.Now = a.Now
	return p
}

// hint says what to do about an error that cannot say it itself.
func hint(err error) string {
	if ctlkit.KindOf(err) == ctlkit.KindAuth {
		return fmt.Sprintf(`run "%s login" again.`, Name)
	}
	return ""
}

// loginError adds what to do to an error from the session.
func loginError(err error) error {
	switch {
	case errors.Is(err, session.ErrNotLoggedIn):
		return ctlkit.Authf("%w", err).WithHint(`run "%s login".`, Name)
	case errors.Is(err, session.ErrExpired):
		return ctlkit.Authf("%w", err).WithHint(`run "%s login" again.`, Name)
	}
	return err
}

// authorize gives the client the login cookie, renewed first when the
// access token behind it is about to run out. trumf.no renews the login on
// its own server, so the cookie is all a page needs.
func (a *App) authorize(ctx context.Context) error {
	if _, err := a.Session.Token(ctx); err != nil {
		return loginError(err)
	}
	login, err := a.Session.Load()
	if err != nil {
		return loginError(err)
	}
	a.Client.Cookie = login.RefreshToken
	return nil
}
