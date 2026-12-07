package settings

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
)

func TestGeneralRoundTripAndCache(t *testing.T) {
	ctx := context.Background()
	s := New(dbtest.Open(t), clock.Real{})

	g, err := s.General(ctx)
	if err != nil || !reflect.DeepEqual(g, DefaultGeneral()) {
		t.Fatalf("defaults = %+v, %v", g, err)
	}

	var changed []string
	s.OnChange(func(k string) { changed = append(changed, k) })

	g.Server.InstanceName = "  Harbour House  "
	g.Server.Bind = " 127.0.0.1 "
	g.Server.PublicURL = "https://stayarr.home.lan/"
	g.Interface.Accent = "teal"
	g.Interface.Clock24 = false
	g.Security.TrustedProxies = []string{" 172.18.0.5/16 ", "", "192.0.2.10", "192.0.2.10"}
	if err := s.SaveGeneral(ctx, g); err != nil {
		t.Fatal(err)
	}
	got, _ := s.General(ctx)
	if got.Server.InstanceName != "Harbour House" || got.Server.Bind != "127.0.0.1" || got.Server.PublicURL != "https://stayarr.home.lan" ||
		got.Interface.Accent != "teal" || got.Interface.Clock24 || strings.Join(got.Security.TrustedProxies, " ") != "172.18.0.0/16 192.0.2.10" {
		t.Fatalf("saved = %+v", got)
	}
	// What is saved is Tidied, exactly: the API key's check compares a save
	// with what is in effect through it (internal/api/keytrust.go).
	if !reflect.DeepEqual(got, g.Tidied()) {
		t.Fatalf("saved %+v, Tidied %+v", got, g.Tidied())
	}
	if len(changed) != 1 || changed[0] != KeyGeneral {
		t.Fatalf("change hooks = %v", changed)
	}
}

func TestGeneralValidation(t *testing.T) {
	tests := []struct {
		name  string
		edit  func(*General)
		field string
	}{
		{"port", func(g *General) { g.Server.Port = 70000 }, "server.port"},
		{"public url", func(g *General) { g.Server.PublicURL = "stayarr.home.lan" }, "server.publicUrl"},
		{"accent", func(g *General) { g.Interface.Accent = "pink" }, "interface.accent"},
		{"language", func(g *General) { g.Metadata.Language = "xx" }, "metadata.language"},
		{"sign-in", func(g *General) { g.Security.SignInMethods = "anyone" }, "security.signInMethods"},
		{"every address trusted", func(g *General) { g.Security.TrustedProxies = []string{"::/0"} }, "security.trustedProxies"},
		{"a proxy by name", func(g *General) { g.Security.TrustedProxies = []string{"traefik"} }, "security.trustedProxies"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := DefaultGeneral()
			tt.edit(&g)
			var ve *ValidationError
			if err := g.Validate(); !errors.As(err, &ve) || ve.Fields[0].Field != tt.field {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestValidatePattern(t *testing.T) {
	for p, ok := range map[string]bool{
		DefaultMediaManagement().SeriesPattern: true,
		"{Movie Title":                         false,
		"Movie Title}":                         false,
		"{a{b}}":                               false,
		"":                                     false,
	} {
		if msg := PatternProblem(p); (msg == "") != ok {
			t.Errorf("PatternProblem(%q) = %q", p, msg)
		}
	}
}

func TestSetupSteps(t *testing.T) {
	ctx := context.Background()
	s := New(dbtest.Open(t), clock.Real{})
	if _, err := s.MarkSetupStep(ctx, 1); err != nil {
		t.Fatal(err)
	}
	_, _ = s.MarkSetupStep(ctx, 1)
	st, _ := s.MarkSetupStep(ctx, 5)
	if len(st.Steps) != 2 || st.Completed {
		t.Fatalf("%+v", st)
	}
	st, _ = s.CompleteSetup(ctx, "empty")
	if !st.Completed || st.LibraryChoice != "empty" || len(st.Steps) != 3 {
		t.Fatalf("%+v", st)
	}
}

// The music inbox is Off on a fresh install, said as "off" (the API's
// choices have no empty one), and so is an empty value saved before.
func TestTheMusicInboxIsOffOnAFreshInstall(t *testing.T) {
	ctx := context.Background()
	s := New(dbtest.Open(t), clock.Real{})
	mm, err := s.MediaManagement(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if mm.MusicInbox != "off" {
		t.Errorf("a fresh install's music inbox: %q", mm.MusicInbox)
	}
	mm.MusicInbox = ""
	if err := s.SaveMediaManagement(ctx, nil, mm); err != nil {
		t.Fatal(err)
	}
	if mm, err = s.MediaManagement(ctx); err != nil || mm.MusicInbox != "off" {
		t.Errorf("an empty value saved before reads %q (%v)", mm.MusicInbox, err)
	}
}

// TestTrustedProxiesRefusal: the words the owner sees for a list that
// can't be saved.
func TestTrustedProxiesRefusal(t *testing.T) {
	g := DefaultGeneral()
	g.Security.TrustedProxies = []string{"0.0.0.0/0"}
	var ve *ValidationError
	if err := g.Validate(); !errors.As(err, &ve) {
		t.Fatalf("err = %v", err)
	}
	want := "0.0.0.0/0 trusts every address, so anyone could claim to be anyone; list your proxy's own address, such as 192.0.2.2."
	if ve.Fields[0].Message != want {
		t.Fatalf("message = %q, want %q", ve.Fields[0].Message, want)
	}
}
