package users

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// CreateExternal creates a member for someone signing in with a media
// server account for the first time.
func (s *Service) CreateExternal(ctx context.Context, source, externalID, name, email string) (dbgen.User, error) {
	var row dbgen.User
	err := s.DB.Tx(ctx, func(q *dbgen.Queries) error {
		var err error
		row, err = s.CreateExternalTx(ctx, q, source, externalID, name, email)
		return err
	})
	if err != nil {
		return dbgen.User{}, err
	}
	s.Log.Info("household member joined via media server", "user_id", row.ID, "source", source)
	return row, nil
}

// CreateExternalTx is CreateExternal in the caller's transaction, for a
// caller that records something about the user in the same one (item 168:
// a carried Seerr user and the mark that says it came in commit together,
// so a retry never brings the same person in twice).
func (s *Service) CreateExternalTx(ctx context.Context, q *dbgen.Queries, source, externalID, name, email string) (dbgen.User, error) {
	base := strings.Map(func(r rune) rune {
		if r == ' ' {
			return '.'
		}
		return r
	}, strings.TrimSpace(name))
	if !usernameRe.MatchString(base) {
		base = source + "-user"
	}
	username := base
	for i := 2; i < 100; i++ {
		if _, err := q.GetUserByUsername(ctx, username); errors.Is(err, sql.ErrNoRows) {
			break
		}
		username = fmt.Sprintf("%s%d", base, i)
	}
	display := strings.TrimSpace(name)
	if display == "" {
		display = username
	}
	if utf8.RuneCountInString(display) > 40 {
		display = string([]rune(display)[:40])
	}
	if email != "" && !strings.Contains(email, "@") {
		email = ""
	}
	row, err := q.CreateHouseholdUser(ctx, dbgen.CreateHouseholdUserParams{Username: username, DisplayName: display, Email: email,
		Role: RoleMember, AuthSource: source, ExternalID: externalID, NotifyJson: "{}", Now: s.Clock.Now().UnixMilli()})
	if err == nil {
		err = s.applyDefaultsTx(ctx, q, row)
	}
	if err != nil {
		return dbgen.User{}, fmt.Errorf("create %s user: %w", source, err)
	}
	return row, nil
}
