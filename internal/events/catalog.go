package events

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

// CatalogMarkdown renders the event catalog (docs/contracts/events.md).
func CatalogMarkdown() string {
	var b strings.Builder
	b.WriteString("# Event catalog\n\n")
	b.WriteString("Generated from the code by `go test ./internal/app -run Catalog -update`; kept in sync by a test.\n\n")
	b.WriteString("Events are published to Pulse only when `events.pulse.enabled` is true. Each is written to an outbox in the\n")
	b.WriteString("same transaction as the change and published after commit by a background publisher, in commit order: while the\n")
	b.WriteString("oldest unpublished event backs off after a failed publish, later events wait for it (an event that exhausts its\n")
	b.WriteString("attempts is marked failed and skipped).\n\n")
	b.WriteString("- **Subject:** `evt.playhead.<entity>.<action>.<key>` (lowercase; `<key>` is the object id, lowercased: Spotify ids are case\n")
	b.WriteString("  sensitive, so identify a Spotify object by the `uri` in the payload). The version is never in the subject.\n")
	b.WriteString("- **Envelope:** CloudEvents-style headers: `id` (ULID, also the idempotency key reused on every retry), `type`\n")
	b.WriteString("  (`playhead.<entity>.<action>.v<N>`), `source` (`events.pulse.source`), `time` (UTC), content type `application/json`.\n")
	b.WriteString("- **Compatibility:** fields are only added; a breaking change publishes a new type version.\n")
	b.WriteString("- **Privacy:** payloads carry what was played, on which device and from which context — the bus stores them in\n")
	b.WriteString("  plain form. Private sessions are not recorded and produce no events (unless `tracker.record_private` is true).\n")
	b.WriteString("  Imported history and plays taken from Spotify's recently played list produce no events. Payloads never\n")
	b.WriteString("  contain tokens or other secrets. Library events carry what was liked or put in a playlist, and playlist names.\n")
	b.WriteString("- **Library events** (`library.*`, `playlist.*`) need `library.enabled`. Spotify sends no notifications, so changes\n")
	b.WriteString("  made in other Spotify apps are found by a check every `library.interval` and carry `detected_by: poll`; changes made\n")
	b.WriteString("  through PlayHead are published at once with `detected_by: playhead`, and each change is published once. The first\n")
	b.WriteString("  check, and the first after the account is connected again, publish nothing. A change undone before the next check\n")
	b.WriteString("  is not seen.\n")
	b.WriteString("- **Inbound:** PlayHead only publishes; it subscribes to nothing.\n\n")
	reg := huma.NewMapRegistry("#/components/schemas/", huma.DefaultSchemaNamer)
	for _, k := range Catalog() {
		fmt.Fprintf(&b, "## `%s`\n\n", k.Type())
		fmt.Fprintf(&b, "- Subject: `%s`\n- Sent when: %s\n\n", k.Subject("<id>"), k.Trigger)
		s := reg.Schema(reflect.TypeOf(k.Example), true, "")
		if s.Ref != "" {
			s = reg.SchemaFromRef(s.Ref)
		}
		js, _ := json.MarshalIndent(inline(reg, s), "", "  ")
		fmt.Fprintf(&b, "```json\n%s\n```\n\n", js)
	}
	return b.String()
}

// inline replaces $refs to registered schemas with their definitions.
func inline(reg huma.Registry, s *huma.Schema) any {
	b, _ := json.Marshal(s)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return walk(reg, m)
}

func walk(reg huma.Registry, v any) any {
	switch x := v.(type) {
	case map[string]any:
		if ref, ok := x["$ref"].(string); ok {
			if rs := reg.SchemaFromRef(ref); rs != nil {
				return inline(reg, rs)
			}
		}
		for k, val := range x {
			x[k] = walk(reg, val)
		}
	case []any:
		for i := range x {
			x[i] = walk(reg, x[i])
		}
	}
	return v
}
