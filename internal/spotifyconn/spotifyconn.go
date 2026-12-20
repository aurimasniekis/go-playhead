// Package spotifyconn owns the connection to the one Spotify account: the
// authorisation-code flow started from Settings, the sealed refresh token and
// the connection status. It is the spotify.Client's TokenStore.
package spotifyconn

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/auth"
	"github.com/aurimasniekis/go-playhead/internal/changes"
	"github.com/aurimasniekis/go-playhead/internal/domain"
	"github.com/aurimasniekis/go-playhead/internal/platform/secretbox"
	"github.com/aurimasniekis/go-playhead/internal/spotify"
)

const (
	accountID = "spotify"
	stateTTL  = 10 * time.Minute
	tokenAAD  = "spotify_account|refresh_token"
)

// Connection statuses.
const (
	StatusNotConfigured  = "not_configured" // no client id and secret on the server
	StatusDisconnected   = "disconnected"
	StatusConnected      = "connected"
	StatusReauthRequired = "reauth_required"
)

// ErrNotConfigured is returned by connect without a Spotify app.
var ErrNotConfigured = domain.Conflict("Spotify is not configured on this server: set spotify.client_id and spotify.client_secret")

// OAuthError is a failed callback; Code goes into the redirect.
type OAuthError struct {
	// Code: sign_in, state, denied, failed, no_refresh_token.
	Code string
}

func (e *OAuthError) Error() string { return "spotify connect failed: " + e.Code }

// Connection describes the Spotify connection. It never carries tokens.
type Connection struct {
	Status        string     `json:"status" enum:"not_configured,disconnected,connected,reauth_required"`
	SpotifyUserID string     `json:"spotify_user_id,omitempty"`
	DisplayName   string     `json:"display_name,omitempty"`
	Scopes        []string   `json:"scopes" doc:"Scopes Spotify granted."`
	MissingScopes []string   `json:"missing_scopes" doc:"Scopes PlayHead asks for that were not granted; the features that need them do not work."`
	ConnectedBy   string     `json:"connected_by,omitempty" doc:"Username of the administrator who connected the account."`
	AuthorizedAt  *time.Time `json:"authorized_at,omitempty"`
	ExpiresAt     *time.Time `json:"expires_at,omitempty" doc:"When Spotify stops accepting the saved authorisation (180 days after it was given). Connect again before then."`
	LastError     string     `json:"last_error,omitempty"`
	RedirectURI   string     `json:"redirect_uri" doc:"The redirect URI to register in the Spotify developer dashboard."`
	Revision      int64      `json:"revision"`
}

// Service manages the connection.
type Service struct {
	domain.Deps
	Box    *secretbox.Box
	Client *spotify.Client
	Log    *slog.Logger
	// OnChange is called after the connection changed (the tracker wakes up).
	OnChange func()
}

func stateHash(state string) string {
	sum := sha256.Sum256([]byte("spotify-oauth-state|" + state))
	return hex.EncodeToString(sum[:])
}

type row struct {
	userID, name, scopes, enc, status, by, lastError string
	authorizedAt                                     sql.NullInt64
	revision                                         int64
}

func (s *Service) load(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) (*row, error) {
	var r row
	var by sql.NullString
	err := q.QueryRowContext(ctx, `SELECT a.spotify_user_id, a.display_name, a.scopes, a.refresh_token_enc, a.status, u.username, a.last_error,
		a.authorized_at, a.revision FROM spotify_account a LEFT JOIN users u ON u.id = a.connected_by WHERE a.id = ?`, accountID).
		Scan(&r.userID, &r.name, &r.scopes, &r.enc, &r.status, &by, &r.lastError, &r.authorizedAt, &r.revision)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	r.by = by.String
	return &r, err
}

// Get returns the connection status.
func (s *Service) Get(ctx context.Context) (*Connection, error) {
	c := &Connection{Status: StatusDisconnected, Scopes: []string{}, MissingScopes: []string{}, RedirectURI: s.Client.RedirectURL()}
	if !s.Client.Configured() {
		c.Status = StatusNotConfigured
		return c, nil
	}
	r, err := s.load(ctx, s.DB.R)
	if err != nil || r == nil {
		return c, err
	}
	c.Status, c.SpotifyUserID, c.DisplayName, c.ConnectedBy, c.LastError, c.Revision = r.status, r.userID, r.name, r.by, r.lastError, r.revision
	if r.status == StatusDisconnected {
		return c, nil
	}
	c.Scopes = strings.Fields(r.scopes)
	granted := map[string]bool{}
	for _, sc := range c.Scopes {
		granted[sc] = true
	}
	for _, want := range spotify.Scopes {
		if !granted[want] {
			c.MissingScopes = append(c.MissingScopes, want)
		}
	}
	if r.authorizedAt.Valid {
		at := domain.FromMS(r.authorizedAt.Int64)
		exp := at.AddDate(0, 0, spotify.RefreshTokenLifetimeDays)
		c.AuthorizedAt, c.ExpiresAt = &at, &exp
	}
	return c, nil
}

// Connected reports whether calls to Spotify can be made.
func (s *Service) Connected(ctx context.Context) bool {
	if !s.Client.Configured() {
		return false
	}
	r, err := s.load(ctx, s.DB.R)
	return err == nil && r != nil && r.status == StatusConnected
}

// ConnectURL starts the authorisation-code flow for the caller's browser
// session and returns Spotify's consent URL.
func (s *Service) ConnectURL(ctx context.Context) (string, error) {
	if !s.Client.Configured() {
		return "", ErrNotConfigured
	}
	p := auth.FromContext(ctx)
	if p.Kind != auth.KindUser || p.SessionID == "" {
		return "", domain.Conflict("connecting Spotify needs a browser session")
	}
	state := base64.RawURLEncoding.EncodeToString(secretbox.Random(32))
	h := stateHash(state)
	err := s.Tx(ctx, func(tx *sql.Tx, now time.Time) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM spotify_oauth_states WHERE expires_at <= ? OR session_id = ?`, domain.MS(now), p.SessionID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO spotify_oauth_states(state_hash, user_id, session_id, expires_at, created_at) VALUES (?, ?, ?, ?, ?)`,
			h, p.UserID, p.SessionID, domain.MS(now.Add(stateTTL)), domain.MS(now))
		return err
	})
	if err != nil {
		return "", err
	}
	return s.Client.AuthorizeURL(state), nil
}

// Callback finishes the flow: the state must have been issued to this session
// and not expired; the code is exchanged and the refresh token sealed.
func (s *Service) Callback(ctx context.Context, state, code, errParam string) error {
	p := auth.FromContext(ctx)
	if p.Kind != auth.KindUser || p.SessionID == "" {
		return &OAuthError{Code: "sign_in"}
	}
	if state == "" {
		return &OAuthError{Code: "state"}
	}
	h := stateHash(state)
	var userID, sessionID string
	var expires int64
	err := s.DB.Tx(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, `SELECT user_id, session_id, expires_at FROM spotify_oauth_states WHERE state_hash = ?`, h).
			Scan(&userID, &sessionID, &expires); err != nil {
			return err
		}
		// Single use, whatever happens next.
		_, err := tx.ExecContext(ctx, `DELETE FROM spotify_oauth_states WHERE state_hash = ?`, h)
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return &OAuthError{Code: "state"}
	}
	if err != nil {
		return err
	}
	if userID != p.UserID || sessionID != p.SessionID || !s.Clock.Now().Before(domain.FromMS(expires)) {
		return &OAuthError{Code: "state"}
	}
	if errParam != "" {
		return &OAuthError{Code: "denied"}
	}
	if code == "" || !s.Client.Configured() {
		return &OAuthError{Code: "failed"}
	}
	tok, err := s.Client.Exchange(ctx, code)
	if err != nil {
		s.Log.WarnContext(ctx, "spotify.exchange_failed", "err", err.Error())
		return &OAuthError{Code: "failed"}
	}
	if tok.RefreshToken == "" {
		return &OAuthError{Code: "no_refresh_token"}
	}
	restore := s.Client.Snapshot()
	s.Client.UseToken(tok)
	var me spotify.User
	if u, err := s.Client.Me(spotify.WithoutRefresh(ctx), spotify.LaneInteractive); err == nil {
		me = *u
	} else if spotify.IsStatus(err, http.StatusUnauthorized) || spotify.IsStatus(err, http.StatusForbidden) {
		// A real authorisation failure: the new token is no good. Whatever
		// connection existed before stays as it was.
		restore()
		s.Log.WarnContext(ctx, "spotify.profile_failed", "err", err.Error())
		return &OAuthError{Code: "failed"}
	} else {
		// Rate limited, a server error, a timeout or a local hold: the token
		// exchange worked, so the connection is saved and the profile is
		// filled in later (FillProfile).
		s.Log.WarnContext(ctx, "spotify.profile_deferred", "err", err.Error())
	}
	err = s.Tx(ctx, func(tx *sql.Tx, now time.Time) error {
		ms := domain.MS(now)
		if _, err := tx.ExecContext(ctx, `INSERT INTO spotify_account(id, spotify_user_id, display_name, scopes, refresh_token_enc, status, connected_by,
				authorized_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'connected', ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET spotify_user_id = excluded.spotify_user_id, display_name = excluded.display_name, scopes = excluded.scopes,
				refresh_token_enc = excluded.refresh_token_enc, status = 'connected', connected_by = excluded.connected_by,
				authorized_at = excluded.authorized_at, last_error = '', updated_at = excluded.updated_at, revision = revision + 1`,
			accountID, me.ID, me.DisplayName, tok.Scope, s.Box.Seal([]byte(tok.RefreshToken), tokenAAD), p.UserID, ms, ms, ms); err != nil {
			return err
		}
		if err := domain.Audit(ctx, tx, now, "spotify.connect", "spotify_account", accountID, auditDetails(me.ID)); err != nil {
			return err
		}
		return changes.Record(ctx, tx, now, changes.Change{Kind: changes.KindSpotify, ID: accountID, Action: changes.Updated})
	})
	if err != nil {
		restore()
		return err
	}
	s.changed()
	return nil
}

func auditDetails(userID string) map[string]any {
	if userID == "" {
		return map[string]any{"profile": "pending"}
	}
	return map[string]any{"spotify_user_id": userID}
}

// FillProfile reads the profile of a connection that was saved without one
// (the read was refused while connecting) and stores it. It does nothing, and
// calls nothing, when there is no such connection. A failed read is simply
// tried again at the next run.
func (s *Service) FillProfile(ctx context.Context) error {
	r, err := s.load(ctx, s.DB.R)
	if err != nil || r == nil || r.status != StatusConnected || r.userID != "" {
		return err
	}
	authorized := r.authorizedAt
	me, err := s.Client.Me(ctx, spotify.LaneBackground)
	if err != nil {
		if spotify.IsStatus(err, http.StatusTooManyRequests) || errors.Is(err, spotify.ErrBusy) {
			return nil
		}
		return err
	}
	if me.ID == "" {
		return nil
	}
	err = s.Tx(ctx, func(tx *sql.Tx, now time.Time) error {
		// Only the connection that was read: a reconnect in between wins.
		res, err := tx.ExecContext(ctx, `UPDATE spotify_account SET spotify_user_id = ?, display_name = ?, updated_at = ?, revision = revision + 1
			WHERE id = ? AND status = 'connected' AND spotify_user_id = '' AND authorized_at IS ?`, me.ID, me.DisplayName, domain.MS(now), accountID, nullInt(authorized))
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil
		}
		if err := domain.Audit(ctx, tx, now, "spotify.profile", "spotify_account", accountID, map[string]any{"spotify_user_id": me.ID}); err != nil {
			return err
		}
		return changes.Record(ctx, tx, now, changes.Change{Kind: changes.KindSpotify, ID: accountID, Action: changes.Updated})
	})
	if err == nil {
		s.changed()
	}
	return err
}

func nullInt(n sql.NullInt64) any {
	if n.Valid {
		return n.Int64
	}
	return nil
}

// Disconnect forgets the refresh token. Recorded plays are kept.
func (s *Service) Disconnect(ctx context.Context) error {
	err := s.Tx(ctx, func(tx *sql.Tx, now time.Time) error {
		res, err := tx.ExecContext(ctx, `UPDATE spotify_account SET status = 'disconnected', refresh_token_enc = '', scopes = '', last_error = '',
			authorized_at = NULL, updated_at = ?, revision = revision + 1 WHERE id = ? AND status <> 'disconnected'`, domain.MS(now), accountID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return domain.Conflict("no Spotify account is connected")
		}
		if err := domain.Audit(ctx, tx, now, "spotify.disconnect", "spotify_account", accountID, nil); err != nil {
			return err
		}
		return changes.Record(ctx, tx, now, changes.Change{Kind: changes.KindSpotify, ID: accountID, Action: changes.Updated})
	})
	if err != nil {
		return err
	}
	s.Client.Forget()
	s.changed()
	return nil
}

func (s *Service) changed() {
	if s.OnChange != nil {
		s.OnChange()
	}
}

// RefreshToken implements spotify.TokenStore.
func (s *Service) RefreshToken(ctx context.Context) (string, error) {
	r, err := s.load(ctx, s.DB.R)
	if err != nil {
		return "", err
	}
	switch {
	case r == nil || r.status == StatusDisconnected:
		return "", spotify.ErrNotConnected
	case r.status == StatusReauthRequired:
		return "", spotify.ErrReauthRequired
	}
	b, err := s.Box.Open(r.enc, tokenAAD)
	if err != nil {
		return "", errors.New("the saved Spotify authorisation cannot be read with this server's secret key; connect the account again")
	}
	return string(b), nil
}

// SaveRefreshToken implements spotify.TokenStore.
func (s *Service) SaveRefreshToken(ctx context.Context, token string) error {
	_, err := s.DB.W.ExecContext(ctx, `UPDATE spotify_account SET refresh_token_enc = ?, updated_at = ? WHERE id = ? AND status = 'connected'`,
		s.Box.Seal([]byte(token), tokenAAD), domain.MS(s.Clock.Now()), accountID)
	return err
}

// MarkReauthRequired implements spotify.TokenStore.
func (s *Service) MarkReauthRequired(ctx context.Context, reason string) error {
	err := s.Tx(ctx, func(tx *sql.Tx, now time.Time) error {
		if _, err := tx.ExecContext(ctx, `UPDATE spotify_account SET status = 'reauth_required', refresh_token_enc = '', last_error = ?, updated_at = ?,
			revision = revision + 1 WHERE id = ? AND status = 'connected'`, reason, domain.MS(now), accountID); err != nil {
			return err
		}
		return changes.Record(ctx, tx, now, changes.Change{Kind: changes.KindSpotify, ID: accountID, Action: changes.Updated})
	})
	if err == nil {
		s.Log.WarnContext(ctx, "spotify.reauth_required", "reason", reason)
		s.changed()
	}
	return err
}

// PruneStates deletes expired authorisation requests.
func (s *Service) PruneStates(ctx context.Context) error {
	_, err := s.DB.W.ExecContext(ctx, `DELETE FROM spotify_oauth_states WHERE expires_at <= ?`, domain.MS(s.Clock.Now()))
	return err
}
