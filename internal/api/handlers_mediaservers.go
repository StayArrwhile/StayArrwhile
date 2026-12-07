package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/mediaserver"
	"github.com/stayarrwhile/stayarrwhile/internal/notify"
	"github.com/stayarrwhile/stayarrwhile/internal/requests"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// mediaSettings is stored under settings key "media_servers".
type mediaSettings struct {
	PlayOpens string `json:"playOpens"`
}

func (s *Server) loadMediaSettings(ctx context.Context) apigen.MediaServerSettings {
	var ms mediaSettings
	_ = s.Settings.LoadJSON(ctx, "media_servers", &ms)
	out := apigen.MediaServerSettings{PlayOpens: apigen.MediaServerSettingsPlayOpens(ms.PlayOpens)}
	if out.PlayOpens == "" {
		out.PlayOpens = apigen.MediaServerSettingsPlayOpensJellyfin
		if servers, err := s.DB.Q.ListMediaServers(ctx); err == nil {
			for _, m := range servers {
				if m.Kind == mediaserver.Jellyfin {
					break
				}
				if m.Kind == mediaserver.Plex {
					out.PlayOpens = apigen.MediaServerSettingsPlayOpensPlex
					break
				}
			}
		}
	}
	g, _ := s.Settings.General(ctx)
	out.HouseholdSignIn = g.Security.SignInMethods != "local"
	return out
}

// ListMediaServers implements GET /mediaservers.
func (s *Server) ListMediaServers(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	ctx := r.Context()
	list, err := s.Media.List(ctx)
	if err != nil {
		s.fail(w, r, "list media servers", err)
		return
	}
	type root struct {
		ID   int64  `json:"id"`
		Path string `json:"path"`
		Kind string `json:"kind"`
	}
	roots := []root{}
	if rs, err := s.DB.Q.ListRootFolders(ctx); err == nil {
		for _, x := range rs {
			roots = append(roots, root{x.ID, x.Path, x.Kind})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"servers": list, "settings": s.loadMediaSettings(ctx), "rootFolders": roots})
}

// PutMediaServerSettings implements PUT /mediaservers/settings.
func (s *Server) PutMediaServerSettings(w http.ResponseWriter, r *http.Request) {
	p, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	var in apigen.MediaServerSettings
	if !decode(w, r, &in) {
		return
	}
	switch in.PlayOpens {
	case apigen.MediaServerSettingsPlayOpensJellyfin, apigen.MediaServerSettingsPlayOpensPlex, apigen.MediaServerSettingsPlayOpensAsk:
	default:
		fieldsProblem(w, []apigen.FieldError{{Field: "playOpens", Message: "Pick Jellyfin, Plex or Ask each time."}})
		return
	}
	ctx := r.Context()
	g, err := s.Settings.General(ctx)
	if err != nil {
		s.fail(w, r, "load settings", err)
		return
	}
	if keyMayNotChangeTrust(w, p, in.HouseholdSignIn != (g.Security.SignInMethods != "local"), "Settings · Connections · Media servers") {
		return
	}
	if err := s.Settings.SaveJSON(ctx, "media_servers", mediaSettings{PlayOpens: string(in.PlayOpens)}); err != nil {
		s.fail(w, r, "save the settings", err)
		return
	}
	want := "local"
	if in.HouseholdSignIn {
		want = "local+media"
	}
	if (g.Security.SignInMethods == "local") != !in.HouseholdSignIn || (in.HouseholdSignIn && g.Security.SignInMethods == "local") {
		g.Security.SignInMethods = want
		if err := s.Settings.SaveGeneral(ctx, g); err != nil {
			s.fail(w, r, "save settings", err)
			return
		}
		s.Bus.Publish(events.SettingsChanged, events.Everyone, map[string]string{"key": settings.KeyGeneral})
	}
	writeJSON(w, http.StatusOK, s.loadMediaSettings(ctx))
}

// The API key's answer to Connect Plex, which links the approving Plex
// account to whoever connects. Connecting or disconnecting another media
// server (somewhere people sign in) answers as every other sign-in change
// does (keytrust.go).
const (
	plexConnectDetail = "Connecting Plex links your Plex account to you, and an API key isn't anyone's account."
	plexConnectFix    = "Sign in as yourself to connect Plex."
)

// ConnectJellyfin implements POST /mediaservers/jellyfin.
func (s *Server) ConnectJellyfin(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdminPerson(w, r, keyTrustDetail, "Sign in as the owner or an admin to connect Jellyfin."); !ok {
		return
	}
	var in mediaserver.JellyfinInput
	if !decode(w, r, &in) {
		return
	}
	srv, err := s.Media.ConnectJellyfin(r.Context(), in)
	if err != nil {
		s.fail(w, r, "connect Jellyfin", err)
		return
	}
	writeJSON(w, http.StatusCreated, srv)
}

// ConnectEmby implements POST /mediaservers/emby (the stub).
func (s *Server) ConnectEmby(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdminPerson(w, r, keyTrustDetail, "Sign in as the owner or an admin to connect Emby."); !ok {
		return
	}
	var in mediaserver.JellyfinInput
	if !decode(w, r, &in) {
		return
	}
	if _, err := s.Media.ConnectEmby(r.Context(), in.URL, in.APIKey); err != nil {
		s.fail(w, r, "connect Emby", err)
		return
	}
	problem(w, http.StatusNotImplemented, "Emby isn't supported yet", "The Emby connector isn't built yet.", "Connect Jellyfin or Plex for now.")
}

// StartPlexConnect implements POST /mediaservers/plex/pin.
func (s *Server) StartPlexConnect(w http.ResponseWriter, r *http.Request) {
	p, ok := requireAdminPerson(w, r, plexConnectDetail, plexConnectFix)
	if !ok {
		return
	}
	u, err := s.actor(r.Context(), p)
	if err != nil {
		s.fail(w, r, "load your account", err)
		return
	}
	f, err := s.Media.StartPin(r.Context(), mediaserver.PurposeConnect, u.ID)
	if err != nil {
		s.fail(w, r, "start the Plex sign-in", err)
		return
	}
	writeJSON(w, http.StatusCreated, f)
}

// CheckPlexConnect implements GET /mediaservers/plex/pin/{flow}.
func (s *Server) CheckPlexConnect(w http.ResponseWriter, r *http.Request, flow string) {
	p, ok := requireAdminPerson(w, r, plexConnectDetail, plexConnectFix)
	if !ok {
		return
	}
	u, err := s.actor(r.Context(), p)
	if err != nil {
		s.fail(w, r, "load your account", err)
		return
	}
	f, err := s.Media.CheckPin(r.Context(), flow, mediaserver.PurposeConnect, u.ID)
	if err != nil {
		s.fail(w, r, "check the Plex sign-in", err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

// ConnectPlex implements POST /mediaservers/plex/connect.
func (s *Server) ConnectPlex(w http.ResponseWriter, r *http.Request) {
	p, ok := requireAdminPerson(w, r, plexConnectDetail, plexConnectFix)
	if !ok {
		return
	}
	var in struct {
		FlowID        string `json:"flowId"`
		MachineID     string `json:"machineId"`
		ConnectionURI string `json:"connectionUri"`
	}
	if !decode(w, r, &in) {
		return
	}
	u, err := s.actor(r.Context(), p)
	if err != nil {
		s.fail(w, r, "load your account", err)
		return
	}
	srv, err := s.Media.ConnectPlex(r.Context(), in.FlowID, u.ID, in.MachineID, in.ConnectionURI)
	if err != nil {
		s.fail(w, r, "connect Plex", err)
		return
	}
	writeJSON(w, http.StatusCreated, srv)
}

// PatchMediaServer implements PATCH /mediaservers/{id}.
func (s *Server) PatchMediaServer(w http.ResponseWriter, r *http.Request, id int64) {
	p, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	var in mediaserver.Patch
	if !decode(w, r, &in) {
		return
	}
	if p.Via == "apikey" {
		// The key may switch what leaves sign-in alone (keytrust.go). A
		// missing server is Update's 404.
		m, err := s.DB.Q.GetMediaServer(r.Context(), id)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			s.fail(w, r, "load the connection", err)
			return
		}
		if err == nil && keyMayNotChangeTrust(w, p, mediaServerSignInChanges(m, in), "Settings · Connections · Media servers") {
			return
		}
	}
	srv, err := s.Media.Update(r.Context(), id, in)
	if err != nil {
		s.fail(w, r, "save the connection", err)
		return
	}
	writeJSON(w, http.StatusOK, srv)
}

// DeleteMediaServer implements DELETE /mediaservers/{id}.
func (s *Server) DeleteMediaServer(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdminPerson(w, r, keyTrustDetail, "Sign in as the owner or an admin to disconnect it."); !ok {
		return
	}
	if err := s.Media.Delete(r.Context(), id); err != nil {
		s.fail(w, r, "disconnect", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// TestMediaServer implements POST /mediaservers/{id}/test.
func (s *Server) TestMediaServer(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	res, err := s.Media.Test(r.Context(), id)
	if err != nil {
		s.fail(w, r, "test the connection", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// MapLibrary implements PUT /mediaservers/{id}/libraries/{key}.
func (s *Server) MapLibrary(w http.ResponseWriter, r *http.Request, id int64, key string) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in struct {
		RootFolderID *int64 `json:"rootFolderId"`
		ServerPath   string `json:"serverPath"`
	}
	if !decode(w, r, &in) {
		return
	}
	srv, err := s.Media.MapLibrary(r.Context(), id, key, in.RootFolderID, in.ServerPath)
	if err != nil {
		s.fail(w, r, "map the library", err)
		return
	}
	writeJSON(w, http.StatusOK, srv)
}

// GetPlayLinks implements GET /play.
func (s *Server) GetPlayLinks(w http.ResponseWriter, r *http.Request, params apigen.GetPlayLinksParams) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	f := s.viewFilter(ctx, p)
	it := mediaserver.Item{Kind: string(params.Kind), ID: params.Id}
	switch params.Kind {
	case apigen.GetPlayLinksParamsKindFilm:
		film, err := s.DB.Q.GetFilm(ctx, params.Id)
		if err != nil || !f.Allows(film.Certification) && !f.Unlimited() {
			problem(w, http.StatusNotFound, "Not found", "That film isn't in the library.", "")
			return
		}
		if film.FileID == nil {
			writeJSON(w, http.StatusOK, apigen.PlayLinks{Links: []apigen.PlayLink{}, Prefer: apigen.PlayLinksPrefer(s.loadMediaSettings(ctx).PlayOpens)})
			return
		}
		it.TMDbID, it.Title, it.Year = int(film.TmdbID), film.Title, int(film.Year)
	case apigen.GetPlayLinksParamsKindSeries:
		sr, err := s.DB.Q.GetSeries(ctx, params.Id)
		if err != nil || !f.Allows(sr.Certification) && !f.Unlimited() {
			problem(w, http.StatusNotFound, "Not found", "That series isn't in the library.", "")
			return
		}
		it.TMDbID, it.Title, it.Year = int(sr.TmdbID), sr.Title, int(sr.Year)
	}
	writeJSON(w, http.StatusOK, s.playLinks(ctx, it))
}

func (s *Server) playLinks(ctx context.Context, it mediaserver.Item) apigen.PlayLinks {
	links := s.Media.PlayLinks(ctx, it)
	out := apigen.PlayLinks{Links: make([]apigen.PlayLink, 0, len(links)), Prefer: apigen.PlayLinksPrefer(s.loadMediaSettings(ctx).PlayOpens)}
	for _, l := range links {
		out.Links = append(out.Links, apigen.PlayLink{ServerId: l.ServerID, Kind: apigen.PlayLinkKind(l.Kind), Server: l.Server, Url: l.URL})
	}
	return out
}

// GetPlayLinksForTitle implements GET /play/title: where a TMDB title can
// be played, in the library or not (the title page's "● On Plex" beside
// "◐ On disk, not in the library", item 105). A library title is looked
// up as Play does; another by its TMDB id, then its title and year.
func (s *Server) GetPlayLinksForTitle(w http.ResponseWriter, r *http.Request, params apigen.GetPlayLinksForTitleParams) {
	// The title page's gates (item 159 A-5): anyone with Discover may ask
	// about any title, a library title is also open to whoever has that
	// library page, and a kids account learns nothing about a title above
	// its limit. The title page is the only caller, so whoever can't open
	// it can't ask here either.
	u, ok := s.requestActorFor(w, r, users.PageDiscover, users.PageFilms, users.PageSeries)
	if !ok {
		return
	}
	ctx := r.Context()
	kind := string(params.Kind)
	it := mediaserver.Item{Kind: kind, TMDbID: int(params.TmdbId), Title: strings.TrimSpace(params.Title)}
	if params.Year != nil {
		it.Year = *params.Year
	}
	p, _ := principal(r)
	f := s.viewFilter(ctx, p)
	allowed, inLibrary := true, false
	switch params.Kind {
	case apigen.GetPlayLinksForTitleParamsKindFilm:
		if film, err := s.DB.Q.GetFilmByTMDB(ctx, params.TmdbId); err == nil {
			inLibrary = true
			allowed = f.Unlimited() || f.Allows(film.Certification)
			it.ID, it.Title, it.Year = film.ID, film.Title, int(film.Year)
		}
	case apigen.GetPlayLinksForTitleParamsKindSeries:
		if sr, err := s.DB.Q.GetSeriesByTMDB(ctx, params.TmdbId); err == nil {
			inLibrary = true
			allowed = f.Unlimited() || f.Allows(sr.Certification)
			it.ID, it.Title, it.Year = sr.ID, sr.Title, int(sr.Year)
		}
	}
	if !u.CanSee(users.PageDiscover) && (!inLibrary || !u.CanSee(kindPage(kind))) {
		problem(w, http.StatusForbidden, "Not available to your account", "Your account can't open that title.",
			"Ask the owner to switch Discover on for you under Settings · Users.")
		return
	}
	if it.Title == "" {
		problem(w, http.StatusBadRequest, "No title", "The servers are searched by the title's name.", "Send the title.")
		return
	}
	if allowed && !inLibrary && u.Role == users.RoleKids && s.Requests != nil {
		// Outside the library the rating is TMDB's, as on the title page,
		// which answers "not here" for a title the limit leaves out.
		allowed = len(s.Requests.Describe(ctx, u, []requests.AskResult{{Kind: kind, TMDbID: int(params.TmdbId)}})) > 0
	}
	if !allowed {
		writeJSON(w, http.StatusOK, apigen.PlayLinks{Links: []apigen.PlayLink{}, Prefer: apigen.PlayLinksPrefer(s.loadMediaSettings(ctx).PlayOpens)})
		return
	}
	writeJSON(w, http.StatusOK, s.playLinks(ctx, it))
}

// --- notifications ---

// GetNotifications implements GET /notifications.
func (s *Server) GetNotifications(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	ctx := r.Context()
	chans, err := s.Notify.Channels(ctx)
	if err != nil {
		s.fail(w, r, "load the channels", err)
		return
	}
	routes, _ := s.Notify.Routes(ctx)
	st, _ := s.Notify.Load(ctx)
	recent, _ := s.Notify.Recent(ctx, 30)
	evs := make([]apigen.NotifyEvent, 0, len(notify.Events))
	for _, e := range notify.Events {
		evs = append(evs, apigen.NotifyEvent{Key: e.Key, Label: e.Label, Example: e.Example})
	}
	writeJSON(w, http.StatusOK, map[string]any{"channels": chans, "routes": routes, "events": evs, "settings": st,
		"held": s.Notify.Held(ctx), "digestNext": s.Notify.NextDigest(st).UnixMilli(), "recent": recent, "now": s.Clock.Now().UnixMilli()})
}

// PutNotifyChannel implements PUT /notifications/channels/{kind}.
func (s *Server) PutNotifyChannel(w http.ResponseWriter, r *http.Request, kind string) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in notify.ChannelInput
	if !decode(w, r, &in) {
		return
	}
	ch, err := s.Notify.PutChannel(r.Context(), kind, in)
	if err != nil {
		s.fail(w, r, "save the channel", err)
		return
	}
	writeJSON(w, http.StatusOK, ch)
}

// TestNotifyChannel implements POST /notifications/channels/{kind}/test.
func (s *Server) TestNotifyChannel(w http.ResponseWriter, r *http.Request, kind string) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	res, err := s.Notify.SendTest(r.Context(), kind)
	if err != nil {
		s.fail(w, r, "send the test", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// PutNotifyRoutes implements PUT /notifications/routes.
func (s *Server) PutNotifyRoutes(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in struct {
		Routes []notify.Route `json:"routes"`
	}
	if !decode(w, r, &in) {
		return
	}
	out, err := s.Notify.SetRoutes(r.Context(), in.Routes)
	if err != nil {
		s.fail(w, r, "save the matrix", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// ResetNotifyRoutes implements POST /notifications/routes/reset.
func (s *Server) ResetNotifyRoutes(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	out, err := s.Notify.ResetRoutes(r.Context())
	if err != nil {
		s.fail(w, r, "reset the matrix", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// PutNotifySettings implements PUT /notifications/settings.
func (s *Server) PutNotifySettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in notify.Settings
	if !decode(w, r, &in) {
		return
	}
	out, err := s.Notify.Save(r.Context(), in)
	if err != nil {
		s.fail(w, r, "save the settings", err)
		return
	}
	s.Notify.Wake()
	writeJSON(w, http.StatusOK, out)
}

// SendNotifyTest implements POST /notifications/test.
func (s *Server) SendNotifyTest(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	res, err := s.Notify.SendTest(r.Context(), "")
	if err != nil {
		s.fail(w, r, "send the test", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// PreviewDigest implements GET /notifications/digest.
func (s *Server) PreviewDigest(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	d, err := s.Notify.RenderDigest(r.Context())
	if err != nil {
		s.fail(w, r, "build the digest", err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// SendTestDigest implements POST /notifications/digest.
func (s *Server) SendTestDigest(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	n, err := s.Notify.SendDigest(r.Context(), true)
	if err != nil {
		s.fail(w, r, "send the digest", err)
		return
	}
	d, _ := s.Notify.RenderDigest(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"routed": n, "digest": d})
}

var _ = strconv.Itoa
