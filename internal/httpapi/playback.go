package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/api"
	"github.com/aurimasniekis/go-playhead/internal/auth"
	"github.com/aurimasniekis/go-playhead/internal/plays"
	"github.com/aurimasniekis/go-playhead/internal/tracker"
)

// Playback exposes the tracker and the listening history.
type Playback struct {
	Tracker *tracker.Service
	Plays   *plays.Service
}

type idPath struct {
	ID string `path:"id" maxLength:"64"`
}

type listPlaysIn struct {
	api.PageParams
	From          time.Time `query:"from" doc:"Only plays that started at or after this time (RFC 3339)."`
	To            time.Time `query:"to" doc:"Only plays that started before this time (RFC 3339)."`
	TrackID       string    `query:"track_id" maxLength:"64"`
	ArtistID      string    `query:"artist_id" maxLength:"64"`
	AlbumID       string    `query:"album_id" maxLength:"64"`
	ContextID     string    `query:"context_id" maxLength:"64"`
	DeviceID      string    `query:"device_id" maxLength:"64"`
	Source        string    `query:"source" enum:"live,recent,import"`
	Q             string    `query:"q" maxLength:"200" doc:"Text to find in the track, artist or album name."`
	MinListenedMS int64     `query:"min_listened_ms" minimum:"0" doc:"Only plays listened to for at least this long."`
	IncludeAll    bool      `query:"include_all" doc:"Also list short listens: finished plays listened to for less than stats.min_listened_percent of the track. Without it they are left out. Each play's counted says which it is."`
}

type detailIn struct {
	ID         string `path:"id" maxLength:"64"`
	IncludeAll bool   `query:"include_all" doc:"Also count short listens (less than stats.min_listened_percent of the track) in the totals and counts."`
}

type deletePlayIn struct {
	ID string `path:"id" maxLength:"64"`
	api.IfMatch
}

type playOut struct {
	ETag string `header:"ETag"`
	Body *plays.Play
}

func body[T any](v *T, err error) (*struct{ Body *T }, error) {
	if err != nil {
		return nil, err
	}
	return &struct{ Body *T }{Body: v}, nil
}

// Register adds the playback, tracker and history operations.
func (h *Playback) Register(a *api.API) {
	registerSpotifyErrors()
	pb, tr, hist, cat := []string{"Playback"}, []string{"Tracker"}, []string{"History"}, []string{"Catalogue"}

	api.Register(a, api.Op{ID: "get-playback", Method: http.MethodGet, Path: "/playback", Summary: "Show what is playing",
		Description: "The playback state as the tracker last saw it: the track, position, device, context, shuffle and repeat. " +
			"It is at most a few seconds old while something plays; call poll-playback for a fresh answer.",
		Tags: pb, Permission: auth.PermPlaybackRead, MCP: api.MCPRead},
		func(ctx context.Context, _ *struct{}) (*struct{ Body *tracker.NowPlaying }, error) {
			return body(h.Tracker.Now(ctx))
		})
	api.Register(a, api.Op{ID: "poll-playback", Method: http.MethodPost, Path: "/playback/poll", Summary: "Ask Spotify what is playing now",
		Description: "Asks Spotify once, outside the tracker's schedule, records what it answers and returns the playback state.",
		Tags:        pb, Permission: auth.PermPlaybackRead, MCP: api.MCPRead},
		func(ctx context.Context, _ *struct{}) (*struct{ Body *tracker.NowPlaying }, error) {
			return body(h.Tracker.PollNow(ctx))
		})

	api.Register(a, api.Op{ID: "get-tracker-status", Method: http.MethodGet, Path: "/tracker", Summary: "Show the tracker's health",
		Description: "Whether PlayHead is recording plays, when it last reached Spotify and why it is not polling when it is not.",
		Tags:        tr, Permission: auth.PermPlaybackRead, MCP: api.MCPRead},
		func(ctx context.Context, _ *struct{}) (*struct{ Body *tracker.Status }, error) {
			return body(h.Tracker.Status(ctx))
		})
	api.Register(a, api.Op{ID: "pause-tracker", Method: http.MethodPost, Path: "/tracker/pause", Summary: "Stop recording plays",
		Description: "Pauses tracking until it is resumed. The open play is closed; nothing is recorded while paused.",
		Tags:        tr, Permission: auth.PermSettingsWrite, MCP: api.MCPNone},
		func(ctx context.Context, _ *struct{}) (*struct{ Body *tracker.Status }, error) {
			return body(h.Tracker.SetPaused(ctx, true))
		})
	api.Register(a, api.Op{ID: "resume-tracker", Method: http.MethodPost, Path: "/tracker/resume", Summary: "Record plays again",
		Tags: tr, Permission: auth.PermSettingsWrite, MCP: api.MCPNone},
		func(ctx context.Context, _ *struct{}) (*struct{ Body *tracker.Status }, error) {
			return body(h.Tracker.SetPaused(ctx, false))
		})

	api.Register(a, api.Op{ID: "list-plays", Method: http.MethodGet, Path: "/plays", Summary: "List the listening history",
		Description: "Recorded plays, newest first. Filter by time range, track, artist, album, context, device or text. " +
			"Short listens (less than stats.min_listened_percent of the track, 35% by default) are left out unless include_all is set.",
		Tags: hist, Permission: auth.PermHistoryRead, MCP: api.MCPRead},
		func(ctx context.Context, in *listPlaysIn) (*struct{ Body api.Page[*plays.Play] }, error) {
			cur, err := api.DecodeCursor(in.Cursor)
			if err != nil {
				return nil, err
			}
			limit := in.NormalizeLimit()
			f := plays.Filter{TrackID: in.TrackID, ArtistID: in.ArtistID, AlbumID: in.AlbumID, ContextID: in.ContextID, DeviceID: in.DeviceID,
				Source: in.Source, Query: in.Q, MinListenedMS: in.MinListenedMS, IncludeAll: in.IncludeAll, Cursor: cur, Limit: limit}
			if !in.From.IsZero() {
				f.From = &in.From
			}
			if !in.To.IsZero() {
				f.To = &in.To
			}
			items, err := h.Plays.List(ctx, f)
			if err != nil {
				return nil, err
			}
			return &struct{ Body api.Page[*plays.Play] }{Body: api.Paginate(items, limit, plays.CursorKey)}, nil
		})
	api.Register(a, api.Op{ID: "get-play", Method: http.MethodGet, Path: "/plays/{id}", Summary: "Show one play",
		Tags: hist, Permission: auth.PermHistoryRead, MCP: api.MCPRead},
		func(ctx context.Context, in *idPath) (*playOut, error) {
			p, err := h.Plays.Get(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			return &playOut{ETag: api.ETag(p.Revision), Body: p}, nil
		})
	api.Register(a, api.Op{ID: "delete-play", Method: http.MethodDelete, Path: "/plays/{id}", Summary: "Delete a play from the history",
		Description: "Removes one recorded play, for example a track that played to an empty room. It cannot be undone.",
		Tags:        hist, Permission: auth.PermHistoryWrite, Status: http.StatusNoContent, MCP: api.MCPDestructive},
		func(ctx context.Context, in *deletePlayIn) (*struct{}, error) {
			rev, err := in.Revision(false)
			if err != nil {
				return nil, err
			}
			return nil, h.Plays.Delete(ctx, in.ID, rev)
		})

	api.Register(a, api.Op{ID: "get-track", Method: http.MethodGet, Path: "/tracks/{id}", Summary: "Show a track and how much it was played",
		Tags: cat, Permission: auth.PermHistoryRead, MCP: api.MCPRead},
		func(ctx context.Context, in *detailIn) (*struct{ Body *plays.TrackDetail }, error) {
			return body(h.Plays.Track(ctx, in.ID, in.IncludeAll))
		})
	api.Register(a, api.Op{ID: "get-artist", Method: http.MethodGet, Path: "/artists/{id}", Summary: "Show an artist and how much they were played",
		Tags: cat, Permission: auth.PermHistoryRead, MCP: api.MCPRead},
		func(ctx context.Context, in *detailIn) (*struct{ Body *plays.ArtistDetail }, error) {
			return body(h.Plays.Artist(ctx, in.ID, in.IncludeAll))
		})
	api.Register(a, api.Op{ID: "get-album", Method: http.MethodGet, Path: "/albums/{id}", Summary: "Show an album and how much it was played",
		Tags: cat, Permission: auth.PermHistoryRead, MCP: api.MCPRead},
		func(ctx context.Context, in *detailIn) (*struct{ Body *plays.AlbumDetail }, error) {
			return body(h.Plays.Album(ctx, in.ID, in.IncludeAll))
		})
}
