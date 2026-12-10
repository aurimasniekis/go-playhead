// Package importer loads Spotify's "Extended streaming history" export (the
// zip Spotify sends on request, or its JSON files) into the plays.
package importer

import (
	"archive/zip"
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path"
	"sort"
	"strings"
	"time"
)

// Row is one entry of the export. Fields PlayHead does not keep (ip_addr,
// username, user agent) are not decoded at all.
type Row struct {
	TS          string  `json:"ts"`
	MSPlayed    int64   `json:"ms_played"`
	TrackURI    *string `json:"spotify_track_uri"`
	TrackName   *string `json:"master_metadata_track_name"`
	ArtistName  *string `json:"master_metadata_album_artist_name"`
	AlbumName   *string `json:"master_metadata_album_album_name"`
	EpisodeURI  *string `json:"spotify_episode_uri"`
	EpisodeName *string `json:"episode_name"`
	ShowName    *string `json:"episode_show_name"`
	ReasonStart *string `json:"reason_start"`
	ReasonEnd   *string `json:"reason_end"`
	Shuffle     *bool   `json:"shuffle"`
	Skipped     *bool   `json:"skipped"`
	Offline     *bool   `json:"offline"`
	Incognito   *bool   `json:"incognito_mode"`
	Platform    *string `json:"platform"`
	Country     *string `json:"conn_country"`
	// EndTime marks the short "account data" export, which has no Spotify
	// URIs and cannot be imported.
	EndTime *string `json:"endTime"`
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// URI returns the track or episode URI ("" when the row has none).
func (r *Row) URI() string {
	if u := str(r.TrackURI); u != "" {
		return u
	}
	return str(r.EpisodeURI)
}

// End parses ts, the time the stream ended (UTC).
func (r *Row) End() (time.Time, bool) {
	t, err := time.Parse(time.RFC3339, r.TS)
	return t, err == nil
}

// ErrFormat means the upload is not an extended streaming history.
var ErrFormat = errors.New("not a Spotify extended streaming history")

// ErrShortFormat means the upload is the short account-data history.
var ErrShortFormat = errors.New("this is the short streaming history from Spotify's account data export; it has no track identifiers. " +
	"Request the \"Extended streaming history\" in Spotify's privacy settings and upload that")

const (
	maxRows         = 5_000_000
	maxDecompressed = 4 << 30
)

// stop ends an iteration early without an error.
var errStop = errors.New("stop")

// historyFile reports whether a zip entry is a history file.
func historyFile(name string) bool {
	base := strings.ToLower(path.Base(name))
	return strings.HasSuffix(base, ".json") && (strings.HasPrefix(base, "streaming_history_") || strings.HasPrefix(base, "endsong"))
}

// eachRow calls fn for every row of the export at file, in a stable order
// (zip entries by name), with the row's index. fn returning errStop ends it.
func eachRow(file string, fn func(i int, r *Row) error) error {
	f, err := os.Open(file) //nolint:gosec // G304: a file this service wrote
	if err != nil {
		return err
	}
	defer f.Close()
	var magic [4]byte
	n, _ := io.ReadFull(f, magic[:])
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	i := 0
	budget := int64(maxDecompressed)
	read := func(rd io.Reader) error {
		lr := &io.LimitedReader{R: rd, N: budget}
		dec := json.NewDecoder(bufio.NewReaderSize(lr, 1<<16))
		tok, err := dec.Token()
		if err != nil || tok != json.Delim('[') {
			return ErrFormat
		}
		for dec.More() {
			var r Row
			if err := dec.Decode(&r); err != nil {
				return ErrFormat
			}
			if r.TS == "" && r.EndTime != nil {
				return ErrShortFormat
			}
			if i >= maxRows {
				return errors.New("the export has more than 5 million rows")
			}
			if err := fn(i, &r); err != nil {
				return err
			}
			i++
		}
		budget = lr.N
		if budget <= 0 {
			return errors.New("the export is larger than 4 GiB when unpacked")
		}
		return nil
	}
	if n == 4 && string(magic[:2]) == "PK" {
		st, err := f.Stat()
		if err != nil {
			return err
		}
		zr, err := zip.NewReader(f, st.Size())
		if err != nil {
			return ErrFormat
		}
		var files []*zip.File
		for _, zf := range zr.File {
			if !zf.FileInfo().IsDir() && historyFile(zf.Name) {
				files = append(files, zf)
			}
		}
		if len(files) == 0 {
			return ErrFormat
		}
		sort.Slice(files, func(a, b int) bool { return files[a].Name < files[b].Name })
		for _, zf := range files {
			rc, err := zf.Open()
			if err != nil {
				return ErrFormat
			}
			err = read(rc)
			_ = rc.Close()
			if err != nil {
				return err
			}
		}
		return nil
	}
	return read(f)
}
