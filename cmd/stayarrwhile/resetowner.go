package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"os"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/auth"
	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/config"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
)

// resetOwner gives the owner a new password from the box itself (field
// notes item 98). A forgotten owner password used to lock the box: people
// can be reset by the owner, but the owner had nobody to ask. There is no
// web reset; running a command inside the container is the proof.
//
//	docker exec -it stayarrwhile stayarrwhile reset-owner
//
// It prints a new password once. With --password-stdin it reads one line
// from standard input instead (never a flag: a flag shows in the process
// list and the shell's history).
func resetOwner(args []string) error {
	return runResetOwner(context.Background(), args, os.Getenv, os.Stdin, os.Stdout, os.Stderr)
}

func runResetOwner(ctx context.Context, args []string, getenv func(string) string, in io.Reader, out, errOut io.Writer) error {
	fset := flag.NewFlagSet("reset-owner", flag.ContinueOnError)
	fset.SetOutput(errOut)
	fromStdin := fset.Bool("password-stdin", false, "read the new password from standard input (one line) instead of making one up")
	if err := fset.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load(getenv)
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	path := cfg.DBPath()
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("there is no database at %s: run this inside the StayArrwhile container "+
			"(docker exec -it stayarrwhile stayarrwhile reset-owner), or set STAYARR_CONFIG to its config folder", path)
	}
	d, err := db.Open(ctx, path)
	if err != nil {
		return err
	}
	defer func() { _ = d.SQL.Close() }()

	password := ""
	if *fromStdin {
		line, err := bufio.NewReader(in).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("read the password: %w", err)
		}
		password = strings.TrimRight(line, "\r\n")
	} else if password, err = newPassword(); err != nil {
		return err
	}

	// The server's log is the one to read; this says what happened on the
	// terminal, without the password.
	log := slog.New(slog.NewTextHandler(errOut, &slog.HandlerOptions{Level: slog.LevelWarn}))
	svc, err := auth.New(d, nil, clock.Real{}, log, auth.DefaultArgon2)
	if err != nil {
		return err
	}
	u, err := svc.ResetOwnerPassword(ctx, password)
	var ve *auth.ValidationError
	if errors.As(err, &ve) && len(ve.Fields) > 0 {
		return errors.New(ve.Fields[0].Message)
	}
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "The owner account %q has a new password.\n", u.Username)
	if !*fromStdin {
		_, _ = fmt.Fprintf(out, "\n    %s\n\nIt is shown only this once. Sign in with it, then choose your own in Account.\n", password)
	}
	_, _ = fmt.Fprintln(out, "Everywhere the owner was signed in has been signed out.")
	return nil
}

// newPassword makes a password that is easy to type from a terminal: five
// groups of four from 31 letters and digits with no look-alikes (0/O, 1/l/I).
// About 99 bits.
func newPassword() (string, error) {
	const alphabet = "abcdefghjkmnpqrstuvwxyz23456789"
	var b strings.Builder
	for i := 0; i < 20; i++ {
		if i > 0 && i%4 == 0 {
			b.WriteByte('-')
		}
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			return "", fmt.Errorf("make a password: %w", err)
		}
		b.WriteByte(alphabet[n.Int64()])
	}
	return b.String(), nil
}
