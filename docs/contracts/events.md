# Event catalog

Generated from the code by `go test ./internal/app -run Catalog -update`; kept in sync by a test.

Events are published to Pulse only when `events.pulse.enabled` is true. Each is written to an outbox in the
same transaction as the change and published after commit by a background publisher, in commit order: while the
oldest unpublished event backs off after a failed publish, later events wait for it (an event that exhausts its
attempts is marked failed and skipped).

- **Subject:** `evt.playhead.<entity>.<action>.<key>` (lowercase; `<key>` is the object id). The version is never in the subject.
- **Envelope:** CloudEvents-style headers: `id` (ULID, also the idempotency key reused on every retry), `type`
  (`playhead.<entity>.<action>.v<N>`), `source` (`events.pulse.source`), `time` (UTC), content type `application/json`.
- **Compatibility:** fields are only added; a breaking change publishes a new type version.
- **Privacy:** payloads carry what was played, on which device and from which context — the bus stores them in
  plain form. Private sessions are not recorded and produce no events (unless `tracker.record_private` is true).
  Imported history and plays taken from Spotify's recently played list produce no events. Payloads never
  contain tokens or other secrets.
- **Inbound:** PlayHead only publishes; it subscribes to nothing.

## `playhead.device.changed.v1`

- Subject: `evt.playhead.device.changed.<id>`
- Sent when: playback moves to another Spotify device. The key is the new device's id.

```json
{
  "additionalProperties": false,
  "properties": {
    "at": {
      "format": "date-time",
      "type": "string"
    },
    "from": {
      "additionalProperties": false,
      "properties": {
        "id": {
          "description": "PlayHead's device id.",
          "type": "string"
        },
        "name": {
          "type": "string"
        },
        "type": {
          "type": "string"
        }
      },
      "required": [
        "id",
        "name",
        "type"
      ],
      "type": "object"
    },
    "play_id": {
      "type": "string"
    },
    "to": {
      "additionalProperties": false,
      "properties": {
        "id": {
          "description": "PlayHead's device id.",
          "type": "string"
        },
        "name": {
          "type": "string"
        },
        "type": {
          "type": "string"
        }
      },
      "required": [
        "id",
        "name",
        "type"
      ],
      "type": "object"
    }
  },
  "required": [
    "to",
    "at"
  ],
  "type": "object"
}
```

## `playhead.playback.paused.v1`

- Subject: `evt.playhead.playback.paused.<id>`
- Sent when: playback is paused. The key is the play id.

```json
{
  "additionalProperties": false,
  "properties": {
    "at": {
      "format": "date-time",
      "type": "string"
    },
    "device": {
      "additionalProperties": false,
      "properties": {
        "id": {
          "description": "PlayHead's device id.",
          "type": "string"
        },
        "name": {
          "type": "string"
        },
        "type": {
          "type": "string"
        }
      },
      "required": [
        "id",
        "name",
        "type"
      ],
      "type": "object"
    },
    "paused_ms": {
      "description": "How long playback was paused (resumed only).",
      "format": "int64",
      "type": "integer"
    },
    "play_id": {
      "type": "string"
    },
    "progress_ms": {
      "format": "int64",
      "type": "integer"
    },
    "track": {
      "additionalProperties": false,
      "properties": {
        "album": {
          "additionalProperties": false,
          "properties": {
            "id": {
              "type": "string"
            },
            "image_url": {
              "description": "Cover art, largest size.",
              "type": "string"
            },
            "image_url_small": {
              "description": "Cover art, smallest size.",
              "type": "string"
            },
            "kind": {
              "enum": [
                "album",
                "single",
                "compilation",
                "show"
              ],
              "type": "string"
            },
            "name": {
              "type": "string"
            },
            "release_date": {
              "type": "string"
            },
            "uri": {
              "description": "Spotify URI.",
              "type": "string"
            }
          },
          "required": [
            "id",
            "uri",
            "kind",
            "name"
          ],
          "type": "object"
        },
        "artists": {
          "items": {
            "additionalProperties": false,
            "properties": {
              "id": {
                "type": "string"
              },
              "name": {
                "type": "string"
              },
              "uri": {
                "description": "Spotify URI.",
                "type": "string"
              }
            },
            "required": [
              "id",
              "uri",
              "name"
            ],
            "type": "object"
          },
          "type": "array"
        },
        "duration_ms": {
          "format": "int64",
          "type": "integer"
        },
        "id": {
          "description": "PlayHead's track id.",
          "type": "string"
        },
        "kind": {
          "enum": [
            "track",
            "episode",
            "local"
          ],
          "type": "string"
        },
        "name": {
          "type": "string"
        },
        "uri": {
          "description": "Spotify URI.",
          "type": "string"
        }
      },
      "required": [
        "id",
        "uri",
        "kind",
        "name",
        "artists",
        "duration_ms"
      ],
      "type": "object"
    }
  },
  "required": [
    "progress_ms",
    "at"
  ],
  "type": "object"
}
```

## `playhead.playback.resumed.v1`

- Subject: `evt.playhead.playback.resumed.<id>`
- Sent when: playback continues after a pause, also when the pause was long enough to have finished the play. The key is the play id.

```json
{
  "additionalProperties": false,
  "properties": {
    "at": {
      "format": "date-time",
      "type": "string"
    },
    "device": {
      "additionalProperties": false,
      "properties": {
        "id": {
          "description": "PlayHead's device id.",
          "type": "string"
        },
        "name": {
          "type": "string"
        },
        "type": {
          "type": "string"
        }
      },
      "required": [
        "id",
        "name",
        "type"
      ],
      "type": "object"
    },
    "paused_ms": {
      "description": "How long playback was paused (resumed only).",
      "format": "int64",
      "type": "integer"
    },
    "play_id": {
      "type": "string"
    },
    "progress_ms": {
      "format": "int64",
      "type": "integer"
    },
    "track": {
      "additionalProperties": false,
      "properties": {
        "album": {
          "additionalProperties": false,
          "properties": {
            "id": {
              "type": "string"
            },
            "image_url": {
              "description": "Cover art, largest size.",
              "type": "string"
            },
            "image_url_small": {
              "description": "Cover art, smallest size.",
              "type": "string"
            },
            "kind": {
              "enum": [
                "album",
                "single",
                "compilation",
                "show"
              ],
              "type": "string"
            },
            "name": {
              "type": "string"
            },
            "release_date": {
              "type": "string"
            },
            "uri": {
              "description": "Spotify URI.",
              "type": "string"
            }
          },
          "required": [
            "id",
            "uri",
            "kind",
            "name"
          ],
          "type": "object"
        },
        "artists": {
          "items": {
            "additionalProperties": false,
            "properties": {
              "id": {
                "type": "string"
              },
              "name": {
                "type": "string"
              },
              "uri": {
                "description": "Spotify URI.",
                "type": "string"
              }
            },
            "required": [
              "id",
              "uri",
              "name"
            ],
            "type": "object"
          },
          "type": "array"
        },
        "duration_ms": {
          "format": "int64",
          "type": "integer"
        },
        "id": {
          "description": "PlayHead's track id.",
          "type": "string"
        },
        "kind": {
          "enum": [
            "track",
            "episode",
            "local"
          ],
          "type": "string"
        },
        "name": {
          "type": "string"
        },
        "uri": {
          "description": "Spotify URI.",
          "type": "string"
        }
      },
      "required": [
        "id",
        "uri",
        "kind",
        "name",
        "artists",
        "duration_ms"
      ],
      "type": "object"
    }
  },
  "required": [
    "progress_ms",
    "at"
  ],
  "type": "object"
}
```

## `playhead.playback.stopped.v1`

- Subject: `evt.playhead.playback.stopped.<id>`
- Sent when: the player goes idle: nothing is loaded any more. The key is the last play id, when there was one.

```json
{
  "additionalProperties": false,
  "properties": {
    "at": {
      "format": "date-time",
      "type": "string"
    },
    "device": {
      "additionalProperties": false,
      "properties": {
        "id": {
          "description": "PlayHead's device id.",
          "type": "string"
        },
        "name": {
          "type": "string"
        },
        "type": {
          "type": "string"
        }
      },
      "required": [
        "id",
        "name",
        "type"
      ],
      "type": "object"
    },
    "paused_ms": {
      "description": "How long playback was paused (resumed only).",
      "format": "int64",
      "type": "integer"
    },
    "play_id": {
      "type": "string"
    },
    "progress_ms": {
      "format": "int64",
      "type": "integer"
    },
    "track": {
      "additionalProperties": false,
      "properties": {
        "album": {
          "additionalProperties": false,
          "properties": {
            "id": {
              "type": "string"
            },
            "image_url": {
              "description": "Cover art, largest size.",
              "type": "string"
            },
            "image_url_small": {
              "description": "Cover art, smallest size.",
              "type": "string"
            },
            "kind": {
              "enum": [
                "album",
                "single",
                "compilation",
                "show"
              ],
              "type": "string"
            },
            "name": {
              "type": "string"
            },
            "release_date": {
              "type": "string"
            },
            "uri": {
              "description": "Spotify URI.",
              "type": "string"
            }
          },
          "required": [
            "id",
            "uri",
            "kind",
            "name"
          ],
          "type": "object"
        },
        "artists": {
          "items": {
            "additionalProperties": false,
            "properties": {
              "id": {
                "type": "string"
              },
              "name": {
                "type": "string"
              },
              "uri": {
                "description": "Spotify URI.",
                "type": "string"
              }
            },
            "required": [
              "id",
              "uri",
              "name"
            ],
            "type": "object"
          },
          "type": "array"
        },
        "duration_ms": {
          "format": "int64",
          "type": "integer"
        },
        "id": {
          "description": "PlayHead's track id.",
          "type": "string"
        },
        "kind": {
          "enum": [
            "track",
            "episode",
            "local"
          ],
          "type": "string"
        },
        "name": {
          "type": "string"
        },
        "uri": {
          "description": "Spotify URI.",
          "type": "string"
        }
      },
      "required": [
        "id",
        "uri",
        "kind",
        "name",
        "artists",
        "duration_ms"
      ],
      "type": "object"
    }
  },
  "required": [
    "progress_ms",
    "at"
  ],
  "type": "object"
}
```

## `playhead.track.finished.v1`

- Subject: `evt.playhead.track.finished.<id>`
- Sent when: a play ends: the track ran out, another started, the player stopped, a pause outlasted `tracker.pause_grace`, or the tracker lost sight of the player. The key is the play id.

```json
{
  "additionalProperties": false,
  "properties": {
    "completed": {
      "description": "Played to (nearly) the end.",
      "type": "boolean"
    },
    "context": {
      "additionalProperties": false,
      "properties": {
        "name": {
          "type": "string"
        },
        "type": {
          "type": "string"
        },
        "uri": {
          "type": "string"
        }
      },
      "required": [
        "uri",
        "type"
      ],
      "type": "object"
    },
    "counted": {
      "description": "Listened long enough to count as a play in the statistics.",
      "type": "boolean"
    },
    "device": {
      "additionalProperties": false,
      "properties": {
        "id": {
          "description": "PlayHead's device id.",
          "type": "string"
        },
        "name": {
          "type": "string"
        },
        "type": {
          "type": "string"
        }
      },
      "required": [
        "id",
        "name",
        "type"
      ],
      "type": "object"
    },
    "end_reason": {
      "description": "trackdone, next, stopped, paused_timeout, private or gap.",
      "type": "string"
    },
    "ended_at": {
      "format": "date-time",
      "type": "string"
    },
    "listened_ms": {
      "description": "Time listened, without pauses.",
      "format": "int64",
      "type": "integer"
    },
    "play_id": {
      "type": "string"
    },
    "segment": {
      "description": "2 and up when the play was continued after a long pause: the earlier finished event of this play_id is superseded.",
      "format": "int64",
      "type": "integer"
    },
    "skipped": {
      "description": "Cut short by another track.",
      "type": "boolean"
    },
    "started_at": {
      "format": "date-time",
      "type": "string"
    },
    "track": {
      "additionalProperties": false,
      "properties": {
        "album": {
          "additionalProperties": false,
          "properties": {
            "id": {
              "type": "string"
            },
            "image_url": {
              "description": "Cover art, largest size.",
              "type": "string"
            },
            "image_url_small": {
              "description": "Cover art, smallest size.",
              "type": "string"
            },
            "kind": {
              "enum": [
                "album",
                "single",
                "compilation",
                "show"
              ],
              "type": "string"
            },
            "name": {
              "type": "string"
            },
            "release_date": {
              "type": "string"
            },
            "uri": {
              "description": "Spotify URI.",
              "type": "string"
            }
          },
          "required": [
            "id",
            "uri",
            "kind",
            "name"
          ],
          "type": "object"
        },
        "artists": {
          "items": {
            "additionalProperties": false,
            "properties": {
              "id": {
                "type": "string"
              },
              "name": {
                "type": "string"
              },
              "uri": {
                "description": "Spotify URI.",
                "type": "string"
              }
            },
            "required": [
              "id",
              "uri",
              "name"
            ],
            "type": "object"
          },
          "type": "array"
        },
        "duration_ms": {
          "format": "int64",
          "type": "integer"
        },
        "id": {
          "description": "PlayHead's track id.",
          "type": "string"
        },
        "kind": {
          "enum": [
            "track",
            "episode",
            "local"
          ],
          "type": "string"
        },
        "name": {
          "type": "string"
        },
        "uri": {
          "description": "Spotify URI.",
          "type": "string"
        }
      },
      "required": [
        "id",
        "uri",
        "kind",
        "name",
        "artists",
        "duration_ms"
      ],
      "type": "object"
    },
    "uncertain": {
      "description": "Timing or listened time is an estimate.",
      "type": "boolean"
    }
  },
  "required": [
    "play_id",
    "track",
    "started_at",
    "ended_at",
    "listened_ms",
    "completed",
    "skipped",
    "counted",
    "uncertain",
    "end_reason",
    "segment"
  ],
  "type": "object"
}
```

## `playhead.track.started.v1`

- Subject: `evt.playhead.track.started.<id>`
- Sent when: the tracker sees a track or episode start playing. The key is the play id.

```json
{
  "additionalProperties": false,
  "properties": {
    "context": {
      "additionalProperties": false,
      "properties": {
        "name": {
          "type": "string"
        },
        "type": {
          "type": "string"
        },
        "uri": {
          "type": "string"
        }
      },
      "required": [
        "uri",
        "type"
      ],
      "type": "object"
    },
    "device": {
      "additionalProperties": false,
      "properties": {
        "id": {
          "description": "PlayHead's device id.",
          "type": "string"
        },
        "name": {
          "type": "string"
        },
        "type": {
          "type": "string"
        }
      },
      "required": [
        "id",
        "name",
        "type"
      ],
      "type": "object"
    },
    "play_id": {
      "type": "string"
    },
    "progress_ms": {
      "description": "Position in the track when PlayHead first saw it.",
      "format": "int64",
      "type": "integer"
    },
    "reason_start": {
      "description": "trackdone, next, repeat, appload or unknown.",
      "type": "string"
    },
    "repeat": {
      "type": "string"
    },
    "shuffle": {
      "type": "boolean"
    },
    "started_at": {
      "format": "date-time",
      "type": "string"
    },
    "track": {
      "additionalProperties": false,
      "properties": {
        "album": {
          "additionalProperties": false,
          "properties": {
            "id": {
              "type": "string"
            },
            "image_url": {
              "description": "Cover art, largest size.",
              "type": "string"
            },
            "image_url_small": {
              "description": "Cover art, smallest size.",
              "type": "string"
            },
            "kind": {
              "enum": [
                "album",
                "single",
                "compilation",
                "show"
              ],
              "type": "string"
            },
            "name": {
              "type": "string"
            },
            "release_date": {
              "type": "string"
            },
            "uri": {
              "description": "Spotify URI.",
              "type": "string"
            }
          },
          "required": [
            "id",
            "uri",
            "kind",
            "name"
          ],
          "type": "object"
        },
        "artists": {
          "items": {
            "additionalProperties": false,
            "properties": {
              "id": {
                "type": "string"
              },
              "name": {
                "type": "string"
              },
              "uri": {
                "description": "Spotify URI.",
                "type": "string"
              }
            },
            "required": [
              "id",
              "uri",
              "name"
            ],
            "type": "object"
          },
          "type": "array"
        },
        "duration_ms": {
          "format": "int64",
          "type": "integer"
        },
        "id": {
          "description": "PlayHead's track id.",
          "type": "string"
        },
        "kind": {
          "enum": [
            "track",
            "episode",
            "local"
          ],
          "type": "string"
        },
        "name": {
          "type": "string"
        },
        "uri": {
          "description": "Spotify URI.",
          "type": "string"
        }
      },
      "required": [
        "id",
        "uri",
        "kind",
        "name",
        "artists",
        "duration_ms"
      ],
      "type": "object"
    }
  },
  "required": [
    "play_id",
    "track",
    "started_at",
    "progress_ms",
    "reason_start",
    "shuffle"
  ],
  "type": "object"
}
```

