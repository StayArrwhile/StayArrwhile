// Package jellyfin talks to a Jellyfin server: server info, libraries,
// path-scoped refreshes after an import, item lookup for "Play" links,
// user sign-in (AuthenticateByName) and messages to a user's open
// sessions. It never changes or deletes media: the only write it makes is
// telling Jellyfin that a folder changed.
package jellyfin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
)

// Client is one Jellyfin server.
type Client struct {
	BaseURL  string // e.g. http://192.0.2.10:8096
	Token    string // API key or a user's access token
	DeviceID string // identifies this StayArrwhile install
	Version  string
	HTTP     *http.Client
}

// Error is a Jellyfin answer in plain words.
type Error struct {
	Status int
	Msg    string
}

func (e *Error) Error() string { return e.Msg }

// ErrUnauthorized means the key, token or password was refused.
var ErrUnauthorized = errors.New("jellyfin refused the credentials")

func (c *Client) authHeader() string {
	v := c.Version
	if v == "" {
		v = "1"
	}
	dev := c.DeviceID
	if dev == "" {
		dev = "stayarrwhile"
	}
	h := fmt.Sprintf(`MediaBrowser Client="StayArrwhile", Device="StayArrwhile", DeviceId="%s", Version="%s"`, dev, v)
	if c.Token != "" {
		h += fmt.Sprintf(`, Token="%s"`, c.Token)
	}
	return h
}

func (c *Client) do(ctx context.Context, method, p string, q url.Values, body, dst any) error {
	u := strings.TrimRight(c.BaseURL, "/") + p
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return fmt.Errorf("jellyfin request: %w", err)
	}
	req.Header.Set("Authorization", c.authHeader())
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	hc := c.HTTP
	if hc == nil {
		hc = httpx.NewClient(15*time.Second, true)
	}
	resp, err := httpx.Do(hc, nil, "", req)
	if err != nil {
		var se *httpx.StatusError
		if errors.As(err, &se) {
			switch se.Code {
			case http.StatusUnauthorized, http.StatusForbidden:
				return fmt.Errorf("%w (HTTP %d)", ErrUnauthorized, se.Code)
			case http.StatusNotFound:
				return &Error{Status: se.Code, Msg: "Jellyfin answered 404: is this the Jellyfin address (with any URL base)?"}
			}
			return &Error{Status: se.Code, Msg: fmt.Sprintf("Jellyfin answered HTTP %d", se.Code)}
		}
		return fmt.Errorf("couldn't reach Jellyfin at %s: %w", c.BaseURL, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if dst == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(dst); err != nil {
		return fmt.Errorf("jellyfin answered something that isn't its JSON (%s): %w", p, err)
	}
	return nil
}

// Info is /System/Info.
type Info struct {
	ServerName string `json:"ServerName"`
	Version    string `json:"Version"`
	ID         string `json:"Id"`
}

// Info returns the server's name, version and id.
func (c *Client) Info(ctx context.Context) (Info, error) {
	var out Info
	err := c.do(ctx, http.MethodGet, "/System/Info", nil, nil, &out)
	if err == nil && out.ID == "" {
		err = &Error{Msg: "That address answered, but not like Jellyfin (no server id)."}
	}
	return out, err
}

// Library is one virtual folder.
type Library struct {
	Name           string   `json:"Name"`
	Locations      []string `json:"Locations"`
	CollectionType string   `json:"CollectionType"`
	ItemID         string   `json:"ItemId"`
}

// Libraries returns the server's libraries (virtual folders).
func (c *Client) Libraries(ctx context.Context) ([]Library, error) {
	var out []Library
	if err := c.do(ctx, http.MethodGet, "/Library/VirtualFolders", nil, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Count returns how many films, series or artists a library holds.
func (c *Client) Count(ctx context.Context, lib Library) (int, error) {
	types := map[string]string{"movies": "Movie", "tvshows": "Series", "music": "MusicArtist"}[lib.CollectionType]
	q := url.Values{"ParentId": {lib.ItemID}, "Recursive": {"true"}, "Limit": {"0"}}
	if types != "" {
		q.Set("IncludeItemTypes", types)
	}
	var out struct {
		Total int `json:"TotalRecordCount"`
	}
	err := c.do(ctx, http.MethodGet, "/Items", q, nil, &out)
	return out.Total, err
}

// Refresh tells Jellyfin that these folders (or files) changed, so it
// rescans only them (POST /Library/Media/Updated).
func (c *Client) Refresh(ctx context.Context, paths ...string) error {
	if len(paths) == 0 {
		return nil
	}
	type update struct {
		Path       string `json:"Path"`
		UpdateType string `json:"UpdateType"`
	}
	body := struct {
		Updates []update `json:"Updates"`
	}{}
	for _, p := range paths {
		body.Updates = append(body.Updates, update{Path: p, UpdateType: "Created"})
	}
	return c.do(ctx, http.MethodPost, "/Library/Media/Updated", nil, body, nil)
}

// User is a Jellyfin account.
type User struct {
	ID     string `json:"Id"`
	Name   string `json:"Name"`
	Policy struct {
		IsAdministrator bool `json:"IsAdministrator"`
		IsDisabled      bool `json:"IsDisabled"`
	} `json:"Policy"`
}

// Users lists the server's accounts (needs an API key or an admin token).
func (c *Client) Users(ctx context.Context) ([]User, error) {
	var out []User
	err := c.do(ctx, http.MethodGet, "/Users", nil, nil, &out)
	return out, err
}

// AuthResult is the answer to AuthenticateByName.
type AuthResult struct {
	User        User   `json:"User"`
	AccessToken string `json:"AccessToken"`
	ServerID    string `json:"ServerId"`
}

// Authenticate signs a user in with their Jellyfin username and password.
// The caller should Logout the returned token once it has the user.
func (c *Client) Authenticate(ctx context.Context, username, password string) (AuthResult, error) {
	anon := *c
	anon.Token = ""
	var out AuthResult
	err := anon.do(ctx, http.MethodPost, "/Users/AuthenticateByName", nil,
		map[string]string{"Username": username, "Pw": password}, &out)
	if err != nil {
		var je *Error
		if errors.As(err, &je) && je.Status == http.StatusBadRequest {
			return out, ErrUnauthorized
		}
		return out, err
	}
	if out.User.ID == "" || out.AccessToken == "" {
		return out, &Error{Msg: "Jellyfin accepted the sign-in but didn't say who you are."}
	}
	return out, nil
}

// Logout ends the session behind token (the one Authenticate made).
func (c *Client) Logout(ctx context.Context, token string) error {
	t := *c
	t.Token = token
	return t.do(ctx, http.MethodPost, "/Sessions/Logout", nil, nil, nil)
}

// Session is one open Jellyfin client.
type Session struct {
	ID         string `json:"Id"`
	UserID     string `json:"UserId"`
	Client     string `json:"Client"`
	DeviceName string `json:"DeviceName"`
}

// Message shows a message on every open session of the Jellyfin user
// userID. It returns how many sessions received it.
func (c *Client) Message(ctx context.Context, userID, header, text string) (int, error) {
	var sessions []Session
	if err := c.do(ctx, http.MethodGet, "/Sessions", url.Values{"ActiveWithinSeconds": {"960"}}, nil, &sessions); err != nil {
		return 0, err
	}
	n := 0
	for _, s := range sessions {
		if !strings.EqualFold(s.UserID, userID) {
			continue
		}
		body := map[string]any{"Header": header, "Text": text, "TimeoutMs": 15000}
		if err := c.do(ctx, http.MethodPost, "/Sessions/"+url.PathEscape(s.ID)+"/Message", nil, body, nil); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// Item is a library item, as far as "Play" needs.
type Item struct {
	ID          string            `json:"Id"`
	Name        string            `json:"Name"`
	Year        int               `json:"ProductionYear"`
	ProviderIDs map[string]string `json:"ProviderIds"`
}

// Find looks up a film ("Movie") or series ("Series") by its TMDB id,
// searching by title and checking provider ids.
func (c *Client) Find(ctx context.Context, itemType string, tmdbID int, title string, year int) (Item, bool, error) {
	q := url.Values{"Recursive": {"true"}, "IncludeItemTypes": {itemType}, "searchTerm": {title},
		"Fields": {"ProviderIds"}, "Limit": {"25"}}
	var out struct {
		Items []Item `json:"Items"`
	}
	if err := c.do(ctx, http.MethodGet, "/Items", q, nil, &out); err != nil {
		return Item{}, false, err
	}
	want := strconv.Itoa(tmdbID)
	for _, it := range out.Items {
		for k, v := range it.ProviderIDs {
			if strings.EqualFold(k, "Tmdb") && v == want {
				return it, true, nil
			}
		}
	}
	for _, it := range out.Items {
		if strings.EqualFold(it.Name, title) && (year == 0 || it.Year == year) {
			return it, true, nil
		}
	}
	return Item{}, false, nil
}

// PlayURL is the Jellyfin web page for an item.
func PlayURL(baseURL, serverID, itemID string) string {
	return strings.TrimRight(baseURL, "/") + "/web/#/details?id=" + url.QueryEscape(itemID) + "&serverId=" + url.QueryEscape(serverID)
}
