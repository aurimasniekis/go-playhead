package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/api"
	"github.com/aurimasniekis/go-playhead/internal/auth"
	"github.com/aurimasniekis/go-playhead/internal/stats"
)

// Stats exposes the listening statistics.
type Stats struct {
	Svc *stats.Service
}

// StatsRange is embedded in every statistics input.
type StatsRange struct {
	Period string    `query:"period" enum:"today,7d,30d,90d,365d,this_week,this_month,this_year,all" doc:"A named range ending now. Default all. 7d means today and the six days before it."`
	From   time.Time `query:"from" doc:"Start of the range (RFC 3339); overrides the period's start."`
	To     time.Time `query:"to" doc:"End of the range, exclusive (RFC 3339); default now."`
	// IncludeAll counts short listens too.
	IncludeAll bool `query:"include_all" doc:"Count every recorded play. Without it, plays listened to for less than stats.min_listened_percent of the track (35% by default) are left out of every figure."`
}

func (h *Stats) rng(in StatsRange) (stats.Range, error) {
	r, err := h.Svc.Resolve(in.Period, in.From, in.To)
	r.IncludeAll = in.IncludeAll
	return r, err
}

type topIn struct {
	StatsRange
	Kind  string `query:"kind" enum:"tracks,artists,albums,contexts" default:"tracks" doc:"What to rank. contexts are the playlists, albums and artists playback was started from."`
	By    string `query:"by" enum:"plays,time,skips" default:"plays"`
	Limit int    `query:"limit" minimum:"1" maximum:"200" default:"20"`
}

type timelineIn struct {
	StatsRange
	Bucket string `query:"bucket" enum:"day,week,month,year" doc:"Step size. Default: chosen from the length of the range."`
}

type breakdownIn struct {
	StatsRange
	By string `query:"by" enum:"device,device_type,context_type,kind,source,platform" default:"device"`
}

type discoveryIn struct {
	StatsRange
	Limit int `query:"limit" minimum:"1" maximum:"100" default:"20"`
}

// Register adds the statistics operations.
func (h *Stats) Register(a *api.API) {
	op := func(id, path, summary, desc string) api.Op {
		return api.Op{ID: id, Method: http.MethodGet, Path: path, Summary: summary, Description: desc, Tags: []string{"Statistics"},
			Permission: auth.PermHistoryRead, MCP: api.MCPRead}
	}
	api.Register(a, op("stats-summary", "/stats/summary", "Summarise listening in a period",
		"Plays, listening time, different tracks, artists and albums, skips, active days and what was new."),
		func(ctx context.Context, in *StatsRange) (*struct{ Body *stats.Summary }, error) {
			r, err := h.rng(*in)
			if err != nil {
				return nil, err
			}
			return body(h.Svc.Summary(ctx, r))
		})
	api.Register(a, op("stats-top", "/stats/top", "Rank the most played tracks, artists, albums or contexts",
		"Ranks by plays, listening time or skips. A play counts for every artist credited on the track."),
		func(ctx context.Context, in *topIn) (*struct{ Body *stats.Top }, error) {
			r, err := h.rng(in.StatsRange)
			if err != nil {
				return nil, err
			}
			return body(h.Svc.Top(ctx, r, in.Kind, in.By, in.Limit))
		})
	api.Register(a, op("stats-timeline", "/stats/timeline", "Show listening over time",
		"Plays and listening time per day, week, month or year. Weeks start on Monday."),
		func(ctx context.Context, in *timelineIn) (*struct{ Body *stats.Timeline }, error) {
			r, err := h.rng(in.StatsRange)
			if err != nil {
				return nil, err
			}
			return body(h.Svc.Timeline(ctx, r, in.Bucket))
		})
	api.Register(a, op("stats-heatmap", "/stats/heatmap", "Show listening by weekday and hour", "When in the week the listening happens."),
		func(ctx context.Context, in *StatsRange) (*struct{ Body *stats.Heatmap }, error) {
			r, err := h.rng(*in)
			if err != nil {
				return nil, err
			}
			return body(h.Svc.Heatmap(ctx, r))
		})
	api.Register(a, op("stats-streaks", "/stats/streaks", "Show listening streaks",
		"The current and the longest run of consecutive days with a play, and the busiest day."),
		func(ctx context.Context, in *StatsRange) (*struct{ Body *stats.Streaks }, error) {
			r, err := h.rng(*in)
			if err != nil {
				return nil, err
			}
			return body(h.Svc.Streaks(ctx, r))
		})
	api.Register(a, op("stats-breakdown", "/stats/breakdown", "Split listening by device, context, kind or source",
		"Listening time and plays per device, device type, context type, item kind (track or episode), source or platform."),
		func(ctx context.Context, in *breakdownIn) (*struct{ Body *stats.Breakdown }, error) {
			r, err := h.rng(in.StatsRange)
			if err != nil {
				return nil, err
			}
			return body(h.Svc.Breakdown(ctx, r, in.By))
		})
	api.Register(a, op("stats-discovery", "/stats/discovery", "List newly discovered artists and tracks",
		"Artists and tracks heard for the first time in the period, most played since first."),
		func(ctx context.Context, in *discoveryIn) (*struct{ Body *stats.Discovery }, error) {
			r, err := h.rng(in.StatsRange)
			if err != nil {
				return nil, err
			}
			return body(h.Svc.Discovery(ctx, r, in.Limit))
		})
}
