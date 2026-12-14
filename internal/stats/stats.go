// Package stats computes listening statistics from the recorded plays. They
// are computed on demand: the history of one listener is small enough (some
// hundred thousand rows) that no summary tables are kept. Days, weeks and
// hours are cut in the configured timezone (locale.timezone), in Go, so
// daylight saving changes are handled by the time package.
package stats

import (
	"context"
	"database/sql"
	"sort"
	"strings"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/domain"
)

// Service computes statistics.
type Service struct {
	domain.Deps
	// MinPlay is how long a play must have been listened to to count as a
	// play (shorter ones still add listening time).
	MinPlay time.Duration
	// MinListenedPercent is stats.min_listened_percent: plays listened to for
	// less than this share of the track are left out of every statistic unless
	// the range asks for all plays. 0 leaves none out. The rule itself is
	// domain.CountedPlay.
	MinListenedPercent int
}

// Range is a half-open time range. A zero From means "from the first play".
type Range struct {
	From, To time.Time
	// IncludeAll counts every recorded play, the short ones too.
	IncludeAll bool
}

// Periods are the named ranges Resolve accepts.
var Periods = []string{"today", "7d", "30d", "90d", "365d", "this_week", "this_month", "this_year", "all"}

// Resolve turns a named period, or explicit bounds, into a range. Explicit
// bounds win over the period.
func (s *Service) Resolve(period string, from, to time.Time) (Range, error) {
	now := s.Clock.Now().In(s.Loc)
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, s.Loc)
	r := Range{To: now}
	switch period {
	case "", "all":
	case "today":
		r.From = day
	case "7d":
		r.From = day.AddDate(0, 0, -6)
	case "30d":
		r.From = day.AddDate(0, 0, -29)
	case "90d":
		r.From = day.AddDate(0, 0, -89)
	case "365d":
		r.From = day.AddDate(0, 0, -364)
	case "this_week":
		r.From = day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7)) // weeks start on Monday
	case "this_month":
		r.From = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, s.Loc)
	case "this_year":
		r.From = time.Date(now.Year(), 1, 1, 0, 0, 0, 0, s.Loc)
	default:
		return r, domain.Invalid("period", "%q is not a period; use %s", period, strings.Join(Periods, ", "))
	}
	if !from.IsZero() {
		r.From = from
	}
	if !to.IsZero() {
		r.To = to
	}
	if !r.From.IsZero() && !r.To.After(r.From) {
		return r, domain.Invalid("to", "to must be after from")
	}
	return r, nil
}

func (r Range) where(col string) (string, []any) {
	if r.From.IsZero() {
		return col + " < ?", []any{r.To.UnixMilli()}
	}
	return col + " >= ? AND " + col + " < ?", []any{r.From.UnixMilli(), r.To.UnixMilli()}
}

// RangeOut echoes the range a result covers.
type RangeOut struct {
	From     *time.Time `json:"from,omitempty" doc:"Absent for all time."`
	To       time.Time  `json:"to"`
	Timezone string     `json:"timezone" doc:"Days, weeks and hours are cut in this timezone."`
}

func (s *Service) out(r Range) RangeOut {
	o := RangeOut{To: r.To.UTC(), Timezone: s.Loc.String()}
	if !r.From.IsZero() {
		f := r.From.UTC()
		o.From = &f
	}
	return o
}

func (s *Service) minMS() int64 { return s.MinPlay.Milliseconds() }

// counted is the condition that keeps short listens out of a query over the
// plays table (alias is its name in the query). It is the only place
// statistics apply the minimum listened share.
func (s *Service) counted(r Range, alias string) string {
	if r.IncludeAll {
		return domain.CountedPlay(alias, 0)
	}
	return domain.CountedPlay(alias, s.MinListenedPercent)
}

// firstPlayed is the SQL for the tracks (kind "tracks") or artists (kind
// "artists") first heard in the range, as rows of (id, first): the id and when
// it was first played. With every play counted it comes from the stored
// first_played_at. Otherwise it starts from the counted plays in the range and
// keeps those with no earlier counted play, so something only ever heard in a
// short listen is not a discovery, and the cost follows the range and not the
// whole history. The arguments are in the order of the placeholders.
func (s *Service) firstPlayed(r Range, kind string) (string, []any) {
	cp := s.counted(r, "p")
	if cp == "1 = 1" {
		alias, table := "t", "tracks"
		if kind == "artists" {
			alias, table = "a", "artists"
		}
		w, args := r.where(alias + ".first_played_at")
		return "SELECT " + alias + ".id AS id, " + alias + ".first_played_at AS first FROM " + table + " " + alias + " WHERE " + w, args
	}
	w, args := r.where("p.started_at")
	q := "SELECT c.id AS id, c.first AS first FROM (SELECT p.track_id AS id, min(p.started_at) AS first FROM plays p WHERE " + w +
		" AND " + cp + " GROUP BY p.track_id) c"
	earlier := "SELECT 1 FROM plays q WHERE q.track_id = c.id"
	if kind == "artists" {
		// One row per track played in the range, then its artists.
		q = "SELECT c.id AS id, c.first AS first FROM (SELECT ta.artist_id AS id, min(pt.first) AS first FROM (SELECT p.track_id AS id, min(p.started_at) AS first" +
			" FROM plays p WHERE " + w + " AND " + cp + " GROUP BY p.track_id) pt JOIN track_artists ta ON ta.track_id = pt.id GROUP BY ta.artist_id) c"
		earlier = "SELECT 1 FROM plays q JOIN track_artists tb ON tb.track_id = q.track_id WHERE tb.artist_id = c.id"
	}
	if !r.From.IsZero() {
		q += " WHERE NOT EXISTS (" + earlier + " AND q.started_at < ? AND " + s.counted(r, "q") + ")"
		args = append(args, r.From.UnixMilli())
	}
	return q, args
}

// ---------- summary ----------

// Summary is the headline numbers of a range.
type Summary struct {
	Range        RangeOut   `json:"range"`
	Plays        int64      `json:"plays" doc:"Plays listened to for at least the minimum (30 seconds by default)."`
	ListenedMS   int64      `json:"listened_ms" doc:"Total listening time, short plays included."`
	Tracks       int64      `json:"tracks" doc:"Different tracks played."`
	Artists      int64      `json:"artists" doc:"Different artists played."`
	Albums       int64      `json:"albums" doc:"Different albums played."`
	Completed    int64      `json:"completed" doc:"Plays that ran to the end."`
	Skipped      int64      `json:"skipped" doc:"Plays cut short by another track."`
	SkipRate     float64    `json:"skip_rate" doc:"Skipped plays divided by all plays that were started, 0 to 1."`
	Started      int64      `json:"started" doc:"All plays that were started, however short."`
	ActiveDays   int        `json:"active_days" doc:"Days with at least one play."`
	NewTracks    int64      `json:"new_tracks" doc:"Tracks heard for the first time in the range."`
	NewArtists   int64      `json:"new_artists" doc:"Artists heard for the first time in the range."`
	FirstPlayAt  *time.Time `json:"first_play_at,omitempty"`
	LastPlayAt   *time.Time `json:"last_play_at,omitempty"`
	DailyAverage int64      `json:"daily_average_ms" doc:"Listening time per day of the range."`
}

// Summary computes the headline numbers.
func (s *Service) Summary(ctx context.Context, r Range) (*Summary, error) {
	out := &Summary{Range: s.out(r)}
	w, args := r.where("p.started_at")
	var first, last sql.NullInt64
	err := s.DB.R.QueryRowContext(ctx, `SELECT coalesce(sum(p.listened_ms >= ?), 0), coalesce(sum(p.listened_ms), 0), count(*),
			count(DISTINCT CASE WHEN p.listened_ms >= ? THEN p.track_id END), coalesce(sum(p.completed), 0), coalesce(sum(p.skipped), 0),
			count(DISTINCT CASE WHEN p.listened_ms >= ? THEN t.album_id END), min(p.started_at), max(p.started_at)
		FROM plays p JOIN tracks t ON t.id = p.track_id WHERE `+w+" AND "+s.counted(r, "p"),
		append([]any{s.minMS(), s.minMS(), s.minMS()}, args...)...).
		Scan(&out.Plays, &out.ListenedMS, &out.Started, &out.Tracks, &out.Completed, &out.Skipped, &out.Albums, &first, &last)
	if err != nil {
		return nil, err
	}
	out.FirstPlayAt, out.LastPlayAt = domain.FromNullMS(first), domain.FromNullMS(last)
	if out.Started > 0 {
		out.SkipRate = float64(out.Skipped) / float64(out.Started)
	}
	if err := s.DB.R.QueryRowContext(ctx, `SELECT count(DISTINCT ta.artist_id) FROM plays p JOIN track_artists ta ON ta.track_id = p.track_id
		WHERE p.listened_ms >= ? AND `+w+" AND "+s.counted(r, "p"), append([]any{s.minMS()}, args...)...).Scan(&out.Artists); err != nil {
		return nil, err
	}
	tq, targs := s.firstPlayed(r, "tracks")
	aq, aargs := s.firstPlayed(r, "artists")
	//nolint:gosec // G202: the pieces are fixed text; every value is a placeholder
	if err := s.DB.R.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM (`+tq+`)), (SELECT count(*) FROM (`+aq+`))`,
		append(targs, aargs...)...).Scan(&out.NewTracks, &out.NewArtists); err != nil {
		return nil, err
	}
	rows, err := s.rows(ctx, r)
	if err != nil {
		return nil, err
	}
	days := map[string]bool{}
	for _, p := range rows {
		days[p.at.Format(time.DateOnly)] = true
	}
	out.ActiveDays = len(days)
	start := r.From
	if start.IsZero() && out.FirstPlayAt != nil {
		start = *out.FirstPlayAt
	}
	if !start.IsZero() {
		n := int64(r.To.Sub(start)/(24*time.Hour)) + 1
		out.DailyAverage = out.ListenedMS / max(n, 1)
	}
	return out, nil
}

// row is one play, with its start in the statistics timezone.
type row struct {
	at       time.Time
	listened int64
}

func (s *Service) rows(ctx context.Context, r Range) ([]row, error) {
	w, args := r.where("started_at")
	rs, err := s.DB.R.QueryContext(ctx, `SELECT started_at, listened_ms FROM plays WHERE listened_ms > 0 AND `+w+" AND "+s.counted(r, "")+` ORDER BY started_at`, args...) //nolint:gosec // G202: w is built from fixed text and placeholders
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var out []row
	for rs.Next() {
		var at, ms int64
		if err := rs.Scan(&at, &ms); err != nil {
			return nil, err
		}
		out = append(out, row{at: time.UnixMilli(at).In(s.Loc), listened: ms})
	}
	return out, rs.Err()
}

// ---------- top lists ----------

// TopItem is one entry of a ranking.
type TopItem struct {
	Rank       int    `json:"rank"`
	ID         string `json:"id" doc:"PlayHead's id; pass it to get_track, get_artist or get_album, or as a filter to list_plays."`
	URI        string `json:"uri" doc:"Spotify URI."`
	Name       string `json:"name"`
	Subtitle   string `json:"subtitle,omitempty" doc:"The artists of a track or album; the type of a context."`
	ImageURL   string `json:"image_url,omitempty"`
	Plays      int64  `json:"plays"`
	ListenedMS int64  `json:"listened_ms"`
	Skips      int64  `json:"skips"`
}

// Top is a ranking.
type Top struct {
	Range RangeOut  `json:"range"`
	Kind  string    `json:"kind"`
	By    string    `json:"by"`
	Items []TopItem `json:"items"`
}

// Top ranks tracks, artists, albums or contexts by plays, listening time or
// skips. A play counts for every artist credited on the track.
func (s *Service) Top(ctx context.Context, r Range, kind, by string, limit int) (*Top, error) {
	w, args := r.where("p.started_at")
	var sel, from, group string
	switch kind {
	case "tracks":
		sel = `t.id, t.spotify_uri, t.name, t.artist_names, coalesce(al.image_url_small, '')`
		from = `plays p JOIN tracks t ON t.id = p.track_id LEFT JOIN albums al ON al.id = t.album_id`
		group = `t.id`
	case "artists":
		sel = `a.id, a.spotify_uri, a.name, '', a.image_url`
		from = `plays p JOIN track_artists ta ON ta.track_id = p.track_id JOIN artists a ON a.id = ta.artist_id`
		group = `a.id`
	case "albums":
		sel = `al.id, al.spotify_uri, al.name, al.artist_names, al.image_url_small`
		from = `plays p JOIN tracks t ON t.id = p.track_id JOIN albums al ON al.id = t.album_id`
		group = `al.id`
	case "contexts":
		sel = `c.id, c.uri, CASE WHEN c.name <> '' THEN c.name ELSE c.uri END, c.type, c.image_url`
		from = `plays p JOIN contexts c ON c.id = p.context_id`
		group = `c.id`
	default:
		return nil, domain.Invalid("kind", "kind must be tracks, artists, albums or contexts")
	}
	order := "n DESC, ms DESC"
	switch by {
	case "", "plays":
		by = "plays"
	case "time":
		order = "ms DESC, n DESC"
	case "skips":
		order = "sk DESC, n DESC"
	default:
		return nil, domain.Invalid("by", "by must be plays, time or skips")
	}
	having := "n > 0 OR ms > 0"
	if by == "skips" {
		having = "sk > 0"
	}
	//nolint:gosec // G202: the pieces are fixed text chosen by a switch; every value is a placeholder
	rows, err := s.DB.R.QueryContext(ctx, `SELECT `+sel+`, coalesce(sum(p.listened_ms >= ?), 0) AS n, coalesce(sum(p.listened_ms), 0) AS ms,
		coalesce(sum(p.skipped), 0) AS sk FROM `+from+` WHERE `+w+" AND "+s.counted(r, "p")+` GROUP BY `+group+` HAVING `+having+` ORDER BY `+order+`, 3 LIMIT ?`,
		append(append([]any{s.minMS()}, args...), limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &Top{Range: s.out(r), Kind: kind, By: by, Items: []TopItem{}}
	for rows.Next() {
		it := TopItem{Rank: len(out.Items) + 1}
		if err := rows.Scan(&it.ID, &it.URI, &it.Name, &it.Subtitle, &it.ImageURL, &it.Plays, &it.ListenedMS, &it.Skips); err != nil {
			return nil, err
		}
		out.Items = append(out.Items, it)
	}
	return out, rows.Err()
}

// ---------- timeline ----------

// Bucket is one step of a timeline.
type Bucket struct {
	Start      string `json:"start" doc:"First day of the bucket, YYYY-MM-DD in the statistics timezone."`
	Plays      int64  `json:"plays"`
	ListenedMS int64  `json:"listened_ms"`
}

// Timeline is listening over time.
type Timeline struct {
	Range   RangeOut `json:"range"`
	Bucket  string   `json:"bucket"`
	Buckets []Bucket `json:"buckets" doc:"Every bucket of the range in order, empty ones included."`
}

func bucketStart(t time.Time, bucket string) time.Time {
	y, m, d := t.Date()
	switch bucket {
	case "week":
		return time.Date(y, m, d-(int(t.Weekday())+6)%7, 0, 0, 0, 0, t.Location())
	case "month":
		return time.Date(y, m, 1, 0, 0, 0, 0, t.Location())
	case "year":
		return time.Date(y, 1, 1, 0, 0, 0, 0, t.Location())
	}
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

func bucketNext(t time.Time, bucket string) time.Time {
	switch bucket {
	case "week":
		return t.AddDate(0, 0, 7)
	case "month":
		return t.AddDate(0, 1, 0)
	case "year":
		return t.AddDate(1, 0, 0)
	}
	return t.AddDate(0, 0, 1)
}

// maxBuckets bounds a timeline's size.
const maxBuckets = 1500

// Timeline buckets plays by day, week, month or year. An empty bucket picks
// one that gives a readable number of steps.
func (s *Service) Timeline(ctx context.Context, r Range, bucket string) (*Timeline, error) {
	rows, err := s.rows(ctx, r)
	if err != nil {
		return nil, err
	}
	start := r.From.In(s.Loc)
	if r.From.IsZero() {
		if len(rows) == 0 {
			return &Timeline{Range: s.out(r), Bucket: "day", Buckets: []Bucket{}}, nil
		}
		start = rows[0].at
	}
	end := r.To.In(s.Loc)
	if bucket == "" {
		switch days := end.Sub(start).Hours() / 24; {
		case days <= 92:
			bucket = "day"
		case days <= 366*2:
			bucket = "week"
		default:
			bucket = "month"
		}
	}
	switch bucket {
	case "day", "week", "month", "year":
	default:
		return nil, domain.Invalid("bucket", "bucket must be day, week, month or year")
	}
	out := &Timeline{Range: s.out(r), Bucket: bucket, Buckets: []Bucket{}}
	index := map[string]int{}
	for t := bucketStart(start, bucket); t.Before(end); t = bucketNext(t, bucket) {
		if len(out.Buckets) >= maxBuckets {
			return nil, domain.Invalid("bucket", "the range has more than %d %ss; use a larger bucket or a shorter range", maxBuckets, bucket)
		}
		key := t.Format(time.DateOnly)
		index[key] = len(out.Buckets)
		out.Buckets = append(out.Buckets, Bucket{Start: key})
	}
	floor := s.minMS()
	for _, p := range rows {
		i, ok := index[bucketStart(p.at, bucket).Format(time.DateOnly)]
		if !ok {
			continue
		}
		out.Buckets[i].ListenedMS += p.listened
		if p.listened >= floor {
			out.Buckets[i].Plays++
		}
	}
	return out, nil
}

// ---------- heatmap ----------

// Cell is one hour of one weekday.
type Cell struct {
	Weekday    int   `json:"weekday" doc:"0 Monday to 6 Sunday."`
	Hour       int   `json:"hour" doc:"0 to 23, in the statistics timezone."`
	Plays      int64 `json:"plays"`
	ListenedMS int64 `json:"listened_ms"`
}

// Heatmap is listening by weekday and hour.
type Heatmap struct {
	Range RangeOut `json:"range"`
	Cells []Cell   `json:"cells" doc:"All 168 cells, Monday 00:00 first."`
}

// Heatmap groups plays by the weekday and hour they started in.
func (s *Service) Heatmap(ctx context.Context, r Range) (*Heatmap, error) {
	rows, err := s.rows(ctx, r)
	if err != nil {
		return nil, err
	}
	out := &Heatmap{Range: s.out(r), Cells: make([]Cell, 168)}
	for i := range out.Cells {
		out.Cells[i].Weekday, out.Cells[i].Hour = i/24, i%24
	}
	floor := s.minMS()
	for _, p := range rows {
		c := &out.Cells[((int(p.at.Weekday())+6)%7)*24+p.at.Hour()]
		c.ListenedMS += p.listened
		if p.listened >= floor {
			c.Plays++
		}
	}
	return out, nil
}

// ---------- streaks ----------

// Day is one day's listening.
type Day struct {
	Date       string `json:"date"`
	Plays      int64  `json:"plays"`
	ListenedMS int64  `json:"listened_ms"`
}

// Streaks are runs of consecutive days with listening.
type Streaks struct {
	Range        RangeOut `json:"range"`
	CurrentDays  int      `json:"current_days" doc:"Consecutive days with a play, ending today or yesterday."`
	LongestDays  int      `json:"longest_days"`
	LongestStart string   `json:"longest_start,omitempty"`
	LongestEnd   string   `json:"longest_end,omitempty"`
	BusiestDay   *Day     `json:"busiest_day,omitempty" doc:"The day with the most listening time."`
}

// Streaks finds listening streaks in the range.
func (s *Service) Streaks(ctx context.Context, r Range) (*Streaks, error) {
	rows, err := s.rows(ctx, r)
	if err != nil {
		return nil, err
	}
	out := &Streaks{Range: s.out(r)}
	floor := s.minMS()
	days := map[string]*Day{}
	for _, p := range rows {
		if p.listened < floor {
			continue
		}
		key := p.at.Format(time.DateOnly)
		d := days[key]
		if d == nil {
			d = &Day{Date: key}
			days[key] = d
		}
		d.Plays++
		d.ListenedMS += p.listened
	}
	keys := make([]string, 0, len(days))
	for k, d := range days {
		keys = append(keys, k)
		if out.BusiestDay == nil || d.ListenedMS > out.BusiestDay.ListenedMS || (d.ListenedMS == out.BusiestDay.ListenedMS && k < out.BusiestDay.Date) {
			out.BusiestDay = d
		}
	}
	sort.Strings(keys)
	next := func(day string) string {
		t, _ := time.ParseInLocation(time.DateOnly, day, time.UTC)
		return t.AddDate(0, 0, 1).Format(time.DateOnly)
	}
	run, runStart := 0, ""
	for i, k := range keys {
		if i > 0 && next(keys[i-1]) == k {
			run++
		} else {
			run, runStart = 1, k
		}
		if run > out.LongestDays {
			out.LongestDays, out.LongestStart, out.LongestEnd = run, runStart, k
		}
	}
	if n := len(keys); n > 0 {
		today := s.Clock.Now().In(s.Loc).Format(time.DateOnly)
		if last := keys[n-1]; last == today || next(last) == today {
			out.CurrentDays = run
		}
	}
	return out, nil
}

// ---------- breakdown ----------

// Part is one slice of a breakdown.
type Part struct {
	Key        string  `json:"key"`
	Name       string  `json:"name"`
	Plays      int64   `json:"plays"`
	ListenedMS int64   `json:"listened_ms"`
	Share      float64 `json:"share" doc:"Part of the range's listening time, 0 to 1."`
}

// Breakdown splits listening by one dimension.
type Breakdown struct {
	Range RangeOut `json:"range"`
	By    string   `json:"by"`
	Items []Part   `json:"items"`
}

// Dimensions are what Breakdown can split by.
var Dimensions = []string{"device", "device_type", "context_type", "kind", "source", "platform"}

// Breakdown splits listening by device, context type, item kind, source or
// platform.
func (s *Service) Breakdown(ctx context.Context, r Range, by string) (*Breakdown, error) {
	var key, name, join string
	switch by {
	case "device":
		key, name, join = `coalesce(d.id, '')`, `coalesce(d.name, 'Unknown')`, `LEFT JOIN devices d ON d.id = p.device_id`
	case "device_type":
		key, join = `coalesce(nullif(d.type, ''), 'unknown')`, `LEFT JOIN devices d ON d.id = p.device_id`
	case "context_type":
		key, join = `coalesce(c.type, 'none')`, `LEFT JOIN contexts c ON c.id = p.context_id`
	case "kind":
		key, join = `t.kind`, `JOIN tracks t ON t.id = p.track_id`
	case "source":
		key = `p.source`
	case "platform":
		key = `CASE WHEN p.platform <> '' THEN p.platform ELSE 'unknown' END`
	default:
		return nil, domain.Invalid("by", "by must be one of %s", strings.Join(Dimensions, ", "))
	}
	if name == "" {
		name = key
	}
	w, args := r.where("p.started_at")
	//nolint:gosec // G202: the pieces are fixed text chosen by a switch; every value is a placeholder
	rows, err := s.DB.R.QueryContext(ctx, `SELECT `+key+` AS k, min(`+name+`), coalesce(sum(p.listened_ms >= ?), 0), coalesce(sum(p.listened_ms), 0) AS ms
		FROM plays p `+join+` WHERE `+w+" AND "+s.counted(r, "p")+` GROUP BY k ORDER BY ms DESC, k`, append([]any{s.minMS()}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &Breakdown{Range: s.out(r), By: by, Items: []Part{}}
	var total int64
	for rows.Next() {
		var p Part
		if err := rows.Scan(&p.Key, &p.Name, &p.Plays, &p.ListenedMS); err != nil {
			return nil, err
		}
		total += p.ListenedMS
		out.Items = append(out.Items, p)
	}
	for i := range out.Items {
		if total > 0 {
			out.Items[i].Share = float64(out.Items[i].ListenedMS) / float64(total)
		}
	}
	return out, rows.Err()
}

// ---------- discovery ----------

// Discovered is something heard for the first time.
type Discovered struct {
	ID            string    `json:"id"`
	URI           string    `json:"uri"`
	Name          string    `json:"name"`
	Subtitle      string    `json:"subtitle,omitempty"`
	ImageURL      string    `json:"image_url,omitempty"`
	FirstPlayedAt time.Time `json:"first_played_at"`
	Plays         int64     `json:"plays" doc:"Plays since, in all time."`
}

// Discovery lists what was new in a range.
type Discovery struct {
	Range   RangeOut     `json:"range"`
	Artists []Discovered `json:"artists" doc:"Artists first heard in the range, most played since first."`
	Tracks  []Discovered `json:"tracks" doc:"Tracks first heard in the range, most played since first."`
}

// Discovery lists the artists and tracks first heard in the range.
func (s *Service) Discovery(ctx context.Context, r Range, limit int) (*Discovery, error) {
	out := &Discovery{Range: s.out(r), Artists: []Discovered{}, Tracks: []Discovered{}}
	load := func(query string, dst *[]Discovered, args ...any) error {
		rows, err := s.DB.R.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var d Discovered
			var at int64
			if err := rows.Scan(&d.ID, &d.URI, &d.Name, &d.Subtitle, &d.ImageURL, &at, &d.Plays); err != nil {
				return err
			}
			d.FirstPlayedAt = domain.FromMS(at)
			*dst = append(*dst, d)
		}
		return rows.Err()
	}
	cp := s.counted(r, "p")
	fq, args := s.firstPlayed(r, "artists")
	//nolint:gosec // G202: the pieces are fixed text; every value is a placeholder
	if err := load(`SELECT a.id, a.spotify_uri, a.name, '', a.image_url, f.first,
			(SELECT count(*) FROM plays p JOIN track_artists ta ON ta.track_id = p.track_id WHERE ta.artist_id = a.id AND p.listened_ms >= ? AND `+cp+`) AS n
		FROM (`+fq+`) f JOIN artists a ON a.id = f.id ORDER BY n DESC, f.first DESC LIMIT ?`, &out.Artists, append(append([]any{s.minMS()}, args...), limit)...); err != nil {
		return nil, err
	}
	fq, args = s.firstPlayed(r, "tracks")
	//nolint:gosec // G202: the pieces are fixed text; every value is a placeholder
	err := load(`SELECT t.id, t.spotify_uri, t.name, t.artist_names, coalesce(al.image_url_small, ''), f.first,
			(SELECT count(*) FROM plays p WHERE p.track_id = t.id AND p.listened_ms >= ? AND `+cp+`) AS n
		FROM (`+fq+`) f JOIN tracks t ON t.id = f.id LEFT JOIN albums al ON al.id = t.album_id ORDER BY n DESC, f.first DESC LIMIT ?`,
		&out.Tracks, append(append([]any{s.minMS()}, args...), limit)...)
	return out, err
}
