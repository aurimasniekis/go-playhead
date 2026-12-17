package httpapi

import (
	"context"
	"net/http"

	"github.com/aurimasniekis/go-playhead/internal/api"
	"github.com/aurimasniekis/go-playhead/internal/auth"
	"github.com/aurimasniekis/go-playhead/internal/player"
)

// Control exposes playback control, search, the library and playlists.
type Control struct {
	Svc *player.Service
}

type playIn struct {
	Body struct {
		URIs           []string `json:"uris,omitempty" maxItems:"100" doc:"Tracks or episodes to play, in order (spotify:track:… URIs or open.spotify.com links)."`
		ContextURI     string   `json:"context_uri,omitempty" maxLength:"300" doc:"An album, artist, playlist or show to play instead of uris."`
		OffsetURI      string   `json:"offset_uri,omitempty" maxLength:"300" doc:"Start the context at this track."`
		OffsetPosition *int     `json:"offset_position,omitempty" minimum:"0" doc:"Or start at this zero-based position."`
		PositionMS     *int64   `json:"position_ms,omitempty" minimum:"0" doc:"Start this far into the first item."`
		DeviceID       string   `json:"device_id,omitempty" maxLength:"128" doc:"Spotify device id from list_devices. Omit to use the active device."`
	}
}

type pauseIn struct {
	Body struct {
		DeviceID string `json:"device_id,omitempty" maxLength:"128" doc:"Spotify device id from list_devices. Omit to use the active device."`
	}
}

type skipIn struct {
	Body struct {
		Direction string `json:"direction,omitempty" enum:"next,previous" default:"next"`
		DeviceID  string `json:"device_id,omitempty" maxLength:"128" doc:"Spotify device id from list_devices. Omit to use the active device."`
	}
}

type seekIn struct {
	Body struct {
		PositionMS int64  `json:"position_ms" minimum:"0" doc:"Position in the current item, in milliseconds."`
		DeviceID   string `json:"device_id,omitempty" maxLength:"128" doc:"Spotify device id from list_devices. Omit to use the active device."`
	}
}

type optionsIn struct {
	Body struct {
		VolumePercent *int    `json:"volume_percent,omitempty" minimum:"0" maximum:"100"`
		Shuffle       *bool   `json:"shuffle,omitempty"`
		Repeat        *string `json:"repeat,omitempty" enum:"off,track,context" doc:"track repeats the current item, context repeats the album or playlist."`
	}
}

type transferIn struct {
	Body struct {
		DeviceID string `json:"device_id" minLength:"1" maxLength:"128" doc:"Spotify device id from list_devices."`
		Play     *bool  `json:"play,omitempty" doc:"true starts playing on the new device; false keeps it paused; omitted keeps the current state."`
	}
}

type queueIn struct {
	Body struct {
		URIs     []string `json:"uris" minItems:"1" maxItems:"20" doc:"Tracks or episodes to queue, in order."`
		DeviceID string   `json:"device_id,omitempty" maxLength:"128" doc:"Spotify device id from list_devices. Omit to use the active device."`
		Position string   `json:"position,omitempty" enum:"end,next" doc:"end (default): behind what is queued. next: in front of what you queued, so it plays first after the current item; the queue you had follows, in its original order. Spotify can only append, so next clears your queue and queues everything again (see clear_queue); it is refused when you have queued 20 or more items."`
	}
}

type searchIn struct {
	Q      string   `query:"q" required:"true" minLength:"1" maxLength:"300" doc:"What to search for. Spotify's field filters work, for example artist:\"Nina Simone\" year:1965."`
	Types  []string `query:"types" doc:"Comma-separated result types: track, artist, album, playlist, episode, show. Default track."`
	Limit  int      `query:"limit" minimum:"1" maximum:"10" default:"10" doc:"Results per type. Spotify allows at most 10."`
	Offset int      `query:"offset" minimum:"0" maximum:"990" default:"0"`
}

// OffsetPage is embedded in the inputs of lists Spotify pages by offset.
type OffsetPage struct {
	Limit  int `query:"limit" minimum:"1" maximum:"50" default:"50"`
	Offset int `query:"offset" minimum:"0" default:"0"`
}

type containsIn struct {
	URIs []string `query:"uris" required:"true" doc:"Comma-separated track or episode URIs (at most 40)."`
}

type urisIn struct {
	Body struct {
		URIs []string `json:"uris" minItems:"1" maxItems:"40" doc:"Track or episode URIs."`
	}
}

type playlistIDIn struct {
	ID string `path:"id" maxLength:"128" doc:"Playlist id or spotify:playlist:… URI."`
}

type playlistItemsIn struct {
	ID string `path:"id" maxLength:"128" doc:"Playlist id or spotify:playlist:… URI."`
	OffsetPage
}

type createPlaylistIn struct {
	Body struct {
		Name        string   `json:"name" minLength:"1" maxLength:"100"`
		Description string   `json:"description,omitempty" maxLength:"300"`
		Public      bool     `json:"public,omitempty" doc:"Default false: a private playlist."`
		URIs        []string `json:"uris,omitempty" maxItems:"100" doc:"Tracks or episodes to put in it."`
	}
}

type updatePlaylistIn struct {
	ID   string `path:"id" maxLength:"128"`
	Body struct {
		Name        *string `json:"name,omitempty" maxLength:"100"`
		Description *string `json:"description,omitempty" maxLength:"300"`
		Public      *bool   `json:"public,omitempty"`
	}
}

type editPlaylistItemsIn struct {
	ID   string `path:"id" maxLength:"128"`
	Body struct {
		URIs     []string `json:"uris" minItems:"1" maxItems:"100" doc:"Track or episode URIs."`
		Position *int     `json:"position,omitempty" minimum:"0" doc:"Insert at this zero-based position (default: at the end)."`
	}
}

type removePlaylistItemsIn struct {
	ID   string `path:"id" maxLength:"128"`
	Body struct {
		URIs []string `json:"uris" minItems:"1" maxItems:"100" doc:"Every occurrence of these tracks or episodes is removed."`
	}
}

const afterCommand = " Spotify takes a moment to apply a command: call poll_playback afterwards to see the result."

// Register adds the control, search, library and playlist operations.
func (h *Control) Register(a *api.API) {
	registerSpotifyErrors()
	pb, lib, pl := []string{"Playback"}, []string{"Search and library"}, []string{"Playlists"}
	none := func(err error) (*struct{}, error) { return nil, err }
	cmd := func(id, path, summary, desc string) api.Op {
		return api.Op{ID: id, Method: http.MethodPost, Path: path, Summary: summary, Description: desc + afterCommand, Tags: pb,
			Permission: auth.PermPlaybackControl, Status: http.StatusNoContent, MCP: api.MCPWrite}
	}

	api.Register(a, api.Op{ID: "list-devices", Method: http.MethodGet, Path: "/playback/devices", Summary: "List the Spotify devices",
		Description: "The Spotify Connect devices that can play right now. A device appears only while its Spotify app is open.",
		Tags:        pb, Permission: auth.PermPlaybackRead, MCP: api.MCPRead},
		func(ctx context.Context, _ *struct{}) (*struct {
			Body struct {
				Items []player.Device `json:"items"`
			}
		}, error) {
			list, err := h.Svc.Devices(ctx)
			if err != nil {
				return nil, err
			}
			out := &struct {
				Body struct {
					Items []player.Device `json:"items"`
				}
			}{}
			out.Body.Items = list
			return out, nil
		})
	api.Register(a, api.Op{ID: "get-queue", Method: http.MethodGet, Path: "/playback/queue", Summary: "Show the queue",
		Description: "The item that is playing and the items that come next.",
		Tags:        pb, Permission: auth.PermPlaybackRead, MCP: api.MCPRead},
		func(ctx context.Context, _ *struct{}) (*struct{ Body *player.Queue }, error) {
			return body(h.Svc.Queue(ctx))
		})

	api.Register(a, cmd("play", "/playback/play", "Start or resume playback",
		"With no arguments, resumes. With uris, plays those tracks. With context_uri, plays an album, artist, playlist or show. "+
			"Fails with no_active_device when no device is active: list the devices and pass device_id. Needs Spotify Premium."),
		func(ctx context.Context, in *playIn) (*struct{}, error) {
			b := in.Body
			return none(h.Svc.Play(ctx, player.PlayInput{URIs: b.URIs, ContextURI: b.ContextURI, OffsetURI: b.OffsetURI, OffsetPosition: b.OffsetPosition,
				PositionMS: b.PositionMS, DeviceID: b.DeviceID}))
		})
	api.Register(a, cmd("pause", "/playback/pause", "Pause playback", "Pauses the active device."),
		func(ctx context.Context, in *pauseIn) (*struct{}, error) {
			return none(h.Svc.Pause(ctx, in.Body.DeviceID))
		})
	api.Register(a, cmd("skip", "/playback/skip", "Skip to the next or previous track", "direction is next (default) or previous."),
		func(ctx context.Context, in *skipIn) (*struct{}, error) {
			return none(h.Svc.Skip(ctx, in.Body.Direction == "previous", in.Body.DeviceID))
		})
	api.Register(a, cmd("seek", "/playback/seek", "Jump to a position in the current track", "Moves to position_ms in the item that is playing."),
		func(ctx context.Context, in *seekIn) (*struct{}, error) {
			return none(h.Svc.Seek(ctx, in.Body.PositionMS, in.Body.DeviceID))
		})
	api.Register(a, cmd("set-playback-options", "/playback/options", "Set volume, shuffle and repeat",
		"Changes any of volume_percent, shuffle and repeat on the active device. Some devices do not allow volume control."),
		func(ctx context.Context, in *optionsIn) (*struct{}, error) {
			return none(h.Svc.SetOptions(ctx, player.Options{VolumePercent: in.Body.VolumePercent, Shuffle: in.Body.Shuffle, Repeat: in.Body.Repeat}))
		})
	api.Register(a, cmd("transfer-playback", "/playback/transfer", "Move playback to another device", "Makes device_id the active device."),
		func(ctx context.Context, in *transferIn) (*struct{}, error) {
			return none(h.Svc.Transfer(ctx, in.Body.DeviceID, in.Body.Play))
		})
	api.Register(a, api.Op{ID: "add-to-queue", Method: http.MethodPost, Path: "/playback/queue", Summary: "Add tracks to the queue",
		Description: "Queues tracks or episodes after the current item, in order, then reads the queue back to confirm each one " +
			"(for up to about 2.5 s). Spotify accepts an add without queueing it when the device is idle or the track cannot play " +
			"in the account's market, so status queued means every item was seen in the queue. Otherwise the call fails with " +
			"queue_not_confirmed, and details.items gives each item's outcome and reason (no_active_device, device_restricted, " +
			"other_device, not_playable, not_seen, unverified, spotify_error, not_sent). Check get_queue before retrying such an item, " +
			"so it is not queued twice. Spotify's queue shows only the next 20 items: when the queue is longer and nothing is wrong " +
			"with the device or the track, the call succeeds with status accepted_unverified and the items confirmed false with reason " +
			"beyond_window. They are probably queued: do NOT add an accepted_unverified item again. Fails with no_active_device when no device is active. " +
			"With position next the items go in front of what you queued: Spotify only appends, so PlayHead clears your queue the way clear_queue does " +
			"(the playing track stays at its position, a paused player stays paused, the tracker records nothing extra), adds the new items, " +
			"adds your old items again in their original order and confirms all of them; the result has the new items, the restored ones and the queue read back. " +
			"Before it changes anything it checks that each new track exists and can play in the account's market, and refuses otherwise. " +
			"It is refused (queue_not_cleared, reason not_visible) when you have queued 20 or more items: it skipped nothing and added nothing but the marker " +
			"(a copy of the playing track that may still be queued), and details.not_queued lists the new items, which were NOT queued. The same code, with another reason, means the clear stopped " +
			"part way (the new items were NOT queued, and details.removed are the items it skipped). Once the queue is cleared every add is tried, whatever happens to the others. " +
			"If an add fails, queue_not_confirmed (or the Spotify error) lists in details.not_restored the removed items known NOT to be queued (add them again) " +
			"and in details.may_be_queued those that may be (check get_queue first). A 429 or an expired login on an add stops the remaining adds, and the queue is then reported in not_restored. Other Spotify clients can change the queue while a play next runs, so check get_queue afterwards. position next is not verified against the real Spotify.",
		Tags: pb, Permission: auth.PermPlaybackControl, MCP: api.MCPWrite},
		func(ctx context.Context, in *queueIn) (*struct{ Body *player.QueueResult }, error) {
			return body(h.Svc.AddToQueueAt(ctx, in.Body.URIs, in.Body.DeviceID, in.Body.Position))
		})

	api.Register(a, api.Op{ID: "clear-queue", Method: http.MethodDelete, Path: "/playback/queue", Summary: "Clear the queue",
		Description: "Removes the items you queued and reads the queue back. Spotify has no clear-queue call, so PlayHead queues the playing track once more " +
			"as a marker (Spotify puts an add after your queued items and before the album's or playlist's), reads where it lands, skips through " +
			"your items onto the marker, checking each skip, and moves the track back to the position it had reached. The album or playlist, shuffle " +
			"and repeat stay, and its upcoming items stay queued. Each skipped item is heard for a moment and is not recorded as a play; a paused " +
			"player may play during the skips and is paused again. Returns status cleared with removed (add them again with add_to_queue to restore " +
			"them) and the queue read back; already_empty when you had queued nothing. Fails with queue_not_cleared, with details reason, removed, " +
			"queue and marker_may_remain, when it stopped part way or could not confirm the result (for example when the queue is longer than the 20 items " +
			"Spotify shows; marker_may_remain says a copy of the playing track PlayHead queued may still be queued, not that it is). When it stopped after some skips, removed holds the items skipped, not the one now playing, the message says what plays now and where the first track was stopped, and queue is a fresh read. It fails with no_active_device when no device is active or nothing is playing. Not verified against the real Spotify.",
		Tags: pb, Permission: auth.PermPlaybackControl, MCP: api.MCPDestructive},
		func(ctx context.Context, _ *struct{}) (*struct{ Body *player.ClearResult }, error) {
			return body(h.Svc.ClearQueue(ctx))
		})
	api.Register(a, api.Op{ID: "search", Method: http.MethodGet, Path: "/search", Summary: "Search Spotify",
		Description: "Searches Spotify's catalogue for tracks, artists, albums, playlists, episodes and shows. " +
			"Spotify returns at most 10 results per type; use offset for more.",
		Tags: lib, Permission: auth.PermLibraryRead, MCP: api.MCPRead},
		func(ctx context.Context, in *searchIn) (*struct{ Body *player.SearchResult }, error) {
			return body(h.Svc.Search(ctx, in.Q, in.Types, in.Limit, in.Offset))
		})
	api.Register(a, api.Op{ID: "list-saved-tracks", Method: http.MethodGet, Path: "/library/tracks", Summary: "List the saved tracks",
		Description: "The connected account's saved (liked) tracks, newest first.",
		Tags:        lib, Permission: auth.PermLibraryRead, MCP: api.MCPRead},
		func(ctx context.Context, in *OffsetPage) (*struct{ Body *player.List[player.Entry] }, error) {
			return body(h.Svc.SavedTracks(ctx, in.Limit, in.Offset))
		})
	api.Register(a, api.Op{ID: "check-saved", Method: http.MethodGet, Path: "/library/contains", Summary: "Check whether tracks are saved",
		Tags: lib, Permission: auth.PermLibraryRead, MCP: api.MCPRead},
		func(ctx context.Context, in *containsIn) (*struct {
			Body struct {
				Items []player.Saved `json:"items"`
			}
		}, error) {
			list, err := h.Svc.Contains(ctx, in.URIs)
			if err != nil {
				return nil, err
			}
			out := &struct {
				Body struct {
					Items []player.Saved `json:"items"`
				}
			}{}
			out.Body.Items = list
			return out, nil
		})
	api.Register(a, api.Op{ID: "save-to-library", Method: http.MethodPost, Path: "/library/save", Summary: "Save tracks to the library",
		Tags: lib, Permission: auth.PermLibraryWrite, Status: http.StatusNoContent, MCP: api.MCPWrite},
		func(ctx context.Context, in *urisIn) (*struct{}, error) {
			return none(h.Svc.Save(ctx, in.Body.URIs, false))
		})
	api.Register(a, api.Op{ID: "remove-from-library", Method: http.MethodPost, Path: "/library/remove", Summary: "Remove tracks from the library",
		Tags: lib, Permission: auth.PermLibraryWrite, Status: http.StatusNoContent, MCP: api.MCPDestructive},
		func(ctx context.Context, in *urisIn) (*struct{}, error) {
			return none(h.Svc.Save(ctx, in.Body.URIs, true))
		})

	api.Register(a, api.Op{ID: "list-playlists", Method: http.MethodGet, Path: "/playlists", Summary: "List the playlists",
		Description: "The playlists the connected account owns or follows.",
		Tags:        pl, Permission: auth.PermLibraryRead, MCP: api.MCPRead},
		func(ctx context.Context, in *OffsetPage) (*struct {
			Body *player.List[player.PlaylistHit]
		}, error) {
			return body(h.Svc.Playlists(ctx, in.Limit, in.Offset))
		})
	api.Register(a, api.Op{ID: "get-playlist", Method: http.MethodGet, Path: "/playlists/{id}", Summary: "Show a playlist",
		Tags: pl, Permission: auth.PermLibraryRead, MCP: api.MCPRead},
		func(ctx context.Context, in *playlistIDIn) (*struct{ Body *player.PlaylistHit }, error) {
			return body(h.Svc.Playlist(ctx, in.ID))
		})
	api.Register(a, api.Op{ID: "list-playlist-items", Method: http.MethodGet, Path: "/playlists/{id}/items", Summary: "List a playlist's tracks",
		Tags: pl, Permission: auth.PermLibraryRead, MCP: api.MCPRead},
		func(ctx context.Context, in *playlistItemsIn) (*struct{ Body *player.List[player.Entry] }, error) {
			return body(h.Svc.PlaylistItems(ctx, in.ID, in.Limit, in.Offset))
		})
	api.Register(a, api.Op{ID: "create-playlist", Method: http.MethodPost, Path: "/playlists", Summary: "Create a playlist",
		Description: "Creates a playlist in the connected account, private unless public is true, optionally with tracks.",
		Tags:        pl, Permission: auth.PermLibraryWrite, Status: http.StatusCreated, MCP: api.MCPWrite},
		func(ctx context.Context, in *createPlaylistIn) (*struct{ Body *player.PlaylistHit }, error) {
			return body(h.Svc.CreatePlaylist(ctx, in.Body.Name, in.Body.Description, in.Body.Public, in.Body.URIs))
		})
	api.Register(a, api.Op{ID: "update-playlist", Method: http.MethodPatch, Path: "/playlists/{id}", Summary: "Rename or describe a playlist",
		Tags: pl, Permission: auth.PermLibraryWrite, MCP: api.MCPWrite},
		func(ctx context.Context, in *updatePlaylistIn) (*struct{ Body *player.PlaylistHit }, error) {
			return body(h.Svc.UpdatePlaylist(ctx, in.ID, in.Body.Name, in.Body.Description, in.Body.Public))
		})
	api.Register(a, api.Op{ID: "add-playlist-items", Method: http.MethodPost, Path: "/playlists/{id}/items", Summary: "Add tracks to a playlist",
		Tags: pl, Permission: auth.PermLibraryWrite, Status: http.StatusNoContent, MCP: api.MCPWrite},
		func(ctx context.Context, in *editPlaylistItemsIn) (*struct{}, error) {
			return none(h.Svc.EditPlaylistItems(ctx, in.ID, in.Body.URIs, in.Body.Position, false))
		})
	api.Register(a, api.Op{ID: "remove-playlist-items", Method: http.MethodPost, Path: "/playlists/{id}/items/remove",
		Summary: "Remove tracks from a playlist",
		Tags:    pl, Permission: auth.PermLibraryWrite, Status: http.StatusNoContent, MCP: api.MCPDestructive},
		func(ctx context.Context, in *removePlaylistItemsIn) (*struct{}, error) {
			return none(h.Svc.EditPlaylistItems(ctx, in.ID, in.Body.URIs, nil, true))
		})
}
