package domain

import "strconv"

// CountedPlay returns the SQL condition that tells a play that counts in the
// history and the statistics from a short listen. It is the one place the
// rule lives; every query over plays that honours it uses this condition.
//
// alias is the plays table's name or alias in the query (for example "p").
// percent is stats.min_listened_percent: a play counts when it was listened to
// for at least that share of the track's length. 0 (or less) turns the rule
// off, and so does a percent of 100 or more being clamped to exactly 100.
//
// A play counts in every case but one, where it is known to be short:
//   - the play is still open (it is being played right now and not final);
//   - the track's length was not recorded (duration_ms is 0), so there is
//     nothing to take a share of;
//   - the listened time is an estimate (uncertain), as for plays recovered from
//     Spotify's recently played list or only seen by the tracker in part, so it
//     is not trusted to exclude. Imported rows are not uncertain: Spotify's own
//     listening time is exact, so the rule applies to them once the length is
//     known.
//
// Otherwise it counts when listened_ms * 100 >= percent * duration_ms, which is
// integer arithmetic: exactly the threshold counts, one millisecond below does
// not. The percent is an integer formatted into the text, so no argument is
// needed and nothing can be injected.
func CountedPlay(alias string, percent int) string {
	if percent <= 0 {
		return "1 = 1"
	}
	if percent > 100 {
		percent = 100
	}
	if alias != "" {
		alias += "."
	}
	return "(" + alias + "ended_at IS NULL OR " + alias + "uncertain = 1 OR " + alias + "duration_ms <= 0 OR " +
		alias + "listened_ms * 100 >= " + strconv.Itoa(percent) + " * " + alias + "duration_ms)"
}
