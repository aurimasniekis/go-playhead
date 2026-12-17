package tracker

import (
	"fmt"
	"testing"
	"time"
)

var t0 = time.Date(2026, 11, 15, 9, 0, 0, 0, time.UTC)

const (
	trackA = "spotify:track:A"
	trackB = "spotify:track:B"
	durA   = 200_000
	durB   = 180_000
)

// sim feeds observations through Step and collects what happened.
type sim struct {
	t      *testing.T
	c      Config
	st     State
	now    time.Time
	n      int
	closed []Play
	kinds  []EffectKind
	fx     []Effect
}

func newSim(t *testing.T) *sim {
	s := &sim{t: t, now: t0}
	s.c = Config{Interval: 5 * time.Second, PauseGrace: 15 * time.Minute, NewID: func(time.Time) string {
		s.n++
		return fmt.Sprintf("ply_%d", s.n)
	}}
	return s
}

// at advances the clock by d and applies o.
func (s *sim) at(d time.Duration, o Obs) {
	s.now = s.now.Add(d)
	var fx []Effect
	s.st, fx = Step(s.c, s.st, o, s.now)
	for _, e := range fx {
		s.kinds = append(s.kinds, e.Kind)
		s.fx = append(s.fx, e)
		if e.Kind == PlayClosed {
			s.closed = append(s.closed, e.Play)
		}
	}
}

func playing(uri string, dur, progress int64) Obs {
	return Obs{Kind: ObsItem, URI: uri, DurationMS: dur, Playing: true, ProgressMS: progress, DeviceKey: "dev1"}
}

func pausedAt(uri string, dur, progress int64) Obs {
	o := playing(uri, dur, progress)
	o.Playing = false
	return o
}

// play polls uri every 5 s from progress `from` up to (not past) `to`. The
// very first observation of a simulation happens at t0.
func (s *sim) play(uri string, dur, from, to int64) {
	for p := from; p <= to; p += 5000 {
		d := 5 * time.Second
		if s.st.ObservedAt.IsZero() {
			d = 0
		}
		s.at(d, playing(uri, dur, p))
	}
}

func (s *sim) count(k EffectKind) int {
	n := 0
	for _, x := range s.kinds {
		if x == k {
			n++
		}
	}
	return n
}

func near(got, want, tol int64) bool { return got >= want-tol && got <= want+tol }

func TestTrackPlaysToItsEndThenNextStarts(t *testing.T) {
	s := newSim(t)
	s.play(trackA, durA, 2000, 197_000)
	s.at(5*time.Second, playing(trackB, durB, 2000)) // A ended 3 s after the last poll
	if len(s.closed) != 1 {
		t.Fatalf("closed %d plays", len(s.closed))
	}
	a := s.closed[0]
	if a.EndReason != EndTrackDone || !a.Completed || a.Skipped || a.Uncertain {
		t.Fatalf("A %+v", a)
	}
	if !near(a.ListenedMS, durA, 1500) {
		t.Fatalf("A listened %d ms of %d", a.ListenedMS, durA)
	}
	if !a.StartedAt.Equal(t0.Add(-2 * time.Second)) {
		t.Fatalf("A started %s: a track caught 2 s in started 2 s earlier", a.StartedAt)
	}
	b := s.st.Play
	if b == nil || b.URI != trackB || b.ReasonStart != StartTrackDone || !b.StartedAt.Equal(a.EndedAt) {
		t.Fatalf("B %+v (A ended %s)", b, a.EndedAt)
	}
	if s.st.Status != StatusPlaying || s.count(PlayOpened) != 2 {
		t.Fatalf("status %s, opened %d", s.st.Status, s.count(PlayOpened))
	}
}

func TestSkipIsNotACompletedPlay(t *testing.T) {
	s := newSim(t)
	s.play(trackA, durA, 0, 40_000)
	s.at(5*time.Second, playing(trackB, durB, 1000))
	a := s.closed[0]
	if a.EndReason != EndNext || !a.Skipped || a.Completed {
		t.Fatalf("A %+v", a)
	}
	if !near(a.ListenedMS, 44_000, 1500) {
		t.Fatalf("A listened %d", a.ListenedMS)
	}
	if s.st.Play.ReasonStart != StartNext {
		t.Fatalf("B reason %s", s.st.Play.ReasonStart)
	}
}

func TestPauseAndResumeDoNotCountPausedTime(t *testing.T) {
	s := newSim(t)
	s.play(trackA, durA, 0, 30_000)
	s.at(5*time.Second, pausedAt(trackA, durA, 33_000)) // paused 3 s after the last poll
	for range 20 {                                      // five minutes paused
		s.at(15*time.Second, pausedAt(trackA, durA, 33_000))
	}
	s.at(15*time.Second, playing(trackA, durA, 34_000))
	s.play(trackA, durA, 39_000, 60_000)
	p := s.st.Play
	if p == nil || p.Pauses != 1 || p.Segment != 1 || len(s.closed) != 0 {
		t.Fatalf("play %+v closed %d", p, len(s.closed))
	}
	if !near(p.ListenedMS, 59_000, 500) {
		t.Fatalf("listened %d, want 59 s (progress reached 59 s without a seek)", p.ListenedMS)
	}
	if s.count(PlaybackPaused) != 1 || s.count(PlaybackResumed) != 1 {
		t.Fatalf("effects %v", s.kinds)
	}
	for _, e := range s.fx {
		if e.Kind == PlaybackResumed && !near(e.PausedMS, 5*60_000+15_000, 1000) {
			t.Fatalf("paused for %d ms", e.PausedMS)
		}
	}
}

func TestLongPauseClosesThePlayAndResumeReopensIt(t *testing.T) {
	s := newSim(t)
	s.play(trackA, durA, 0, 50_000)
	s.at(5*time.Second, pausedAt(trackA, durA, 52_000))
	pausedSince := s.now
	for range 70 { // 17.5 minutes
		s.at(15*time.Second, pausedAt(trackA, durA, 52_000))
	}
	if len(s.closed) != 1 || s.closed[0].EndReason != EndPausedTimeout || !s.closed[0].EndedAt.Equal(pausedSince) {
		t.Fatalf("closed %+v", s.closed)
	}
	if s.st.Play != nil || s.st.Status != StatusPaused {
		t.Fatalf("state %+v", s.st)
	}
	if s.count(PlayReopened) != 0 || s.count(PlayOpened) != 1 {
		t.Fatalf("a paused track was reopened or opened again: %v", s.kinds)
	}
	// Two hours later the listener continues.
	s.at(2*time.Hour, playing(trackA, durA, 52_000))
	s.play(trackA, durA, 57_000, 197_000)
	s.at(5*time.Second, playing(trackB, durB, 2000))
	if s.count(PlayOpened) != 2 || s.count(PlayReopened) != 1 { // A, then B; A reopened once
		t.Fatalf("effects %v", s.kinds)
	}
	a := s.closed[len(s.closed)-1]
	if a.ID != "ply_1" || a.Segment != 2 || !a.Completed || a.EndReason != EndTrackDone || !near(a.ListenedMS, durA, 2000) {
		t.Fatalf("A after resume %+v", a)
	}
}

func TestSeekForwardAndBackKeepOnePlay(t *testing.T) {
	s := newSim(t)
	s.play(trackA, durA, 0, 20_000)
	s.at(5*time.Second, playing(trackA, durA, 120_000)) // jumped forward
	s.play(trackA, durA, 125_000, 140_000)
	s.at(5*time.Second, playing(trackA, durA, 30_000)) // jumped back
	s.play(trackA, durA, 35_000, 50_000)
	p := s.st.Play
	if len(s.closed) != 0 || p.Seeks != 2 || p.ID != "ply_1" {
		t.Fatalf("play %+v closed %v", p, s.closed)
	}
	// 20 s + 5 + 20 + 5 + 20 = 70 s of wall time were listened to.
	if !near(p.ListenedMS, 70_000, 1500) {
		t.Fatalf("listened %d", p.ListenedMS)
	}
	if p.MaxProgressMS != 140_000 {
		t.Fatalf("max progress %d", p.MaxProgressMS)
	}
}

func TestRepeatOneCountsEveryRound(t *testing.T) {
	s := newSim(t)
	for range 3 {
		s.play(trackA, durA, 2000, 197_000)
	}
	if len(s.closed) != 2 || s.st.Play == nil {
		t.Fatalf("closed %d", len(s.closed))
	}
	for _, p := range s.closed {
		if p.EndReason != EndTrackDone || !p.Completed || !near(p.ListenedMS, durA, 2500) {
			t.Fatalf("round %+v", p)
		}
	}
	if s.st.Play.ReasonStart != StartRepeat {
		t.Fatalf("third round reason %s", s.st.Play.ReasonStart)
	}
}

func TestPlayerGoingIdleClosesAfterTwoEmptyPolls(t *testing.T) {
	s := newSim(t)
	s.play(trackA, durA, 0, 60_000)
	s.at(5*time.Second, Obs{})
	if len(s.closed) != 0 {
		t.Fatal("one empty poll closed the play")
	}
	s.at(5*time.Second, playing(trackA, durA, 70_000)) // it was a glitch
	if len(s.closed) != 0 || s.st.Play.ListenedMS < 65_000 {
		t.Fatalf("glitch handling %+v", s.st.Play)
	}
	last := s.now
	s.at(5*time.Second, Obs{})
	s.at(30*time.Second, Obs{})
	if len(s.closed) != 1 || s.closed[0].EndReason != EndStopped || !s.closed[0].EndedAt.Equal(last) {
		t.Fatalf("closed %+v, want ended %s", s.closed, last)
	}
	if s.st.Status != StatusIdle || s.count(PlaybackStopped) != 1 {
		t.Fatalf("status %s effects %v", s.st.Status, s.kinds)
	}
	s.at(30*time.Second, Obs{})
	if s.count(PlaybackStopped) != 1 {
		t.Fatal("stopped reported twice")
	}
	s.at(30*time.Second, playing(trackB, durB, 0))
	if s.st.Play.ReasonStart != StartAppLoad {
		t.Fatalf("reason %s", s.st.Play.ReasonStart)
	}
}

func TestPausedItemWithoutAPlayOpensNothing(t *testing.T) {
	s := newSim(t)
	for range 100 {
		s.at(15*time.Second, pausedAt(trackA, durA, 12_000))
	}
	if s.count(PlayOpened) != 0 || s.st.Play != nil || s.st.Status != StatusPaused {
		t.Fatalf("state %+v effects %v", s.st, s.kinds)
	}
	s.at(15*time.Second, playing(trackA, durA, 12_500))
	if s.st.Play == nil || s.st.Status != StatusPlaying {
		t.Fatal("playing did not open a play")
	}
}

func TestPrivateSessionIsNotRecorded(t *testing.T) {
	s := newSim(t)
	s.play(trackA, durA, 0, 30_000)
	last := s.now
	s.at(5*time.Second, Obs{Kind: ObsPrivate, URI: trackB, DurationMS: durB, Playing: true, ProgressMS: 1000})
	s.at(5*time.Second, Obs{Kind: ObsPrivate, URI: trackB, DurationMS: durB, Playing: true, ProgressMS: 6000})
	if len(s.closed) != 1 || s.closed[0].EndReason != EndPrivate || !s.closed[0].EndedAt.Equal(last) || s.st.Play != nil || s.st.Status != StatusPrivate {
		t.Fatalf("closed %+v state %+v", s.closed, s.st)
	}
	if s.count(PlayOpened) != 1 {
		t.Fatal("a private track opened a play")
	}
	s.c.RecordPrivate = true
	s.at(5*time.Second, Obs{Kind: ObsPrivate, URI: trackB, DurationMS: durB, Playing: true, ProgressMS: 11_000})
	if s.st.Play == nil || s.st.Play.URI != trackB {
		t.Fatal("record_private did not record")
	}
}

func TestMissedPollsAreCreditedButMarkedUncertain(t *testing.T) {
	s := newSim(t)
	s.play(trackA, 600_000, 0, 30_000)
	s.at(3*time.Minute, playing(trackA, 600_000, 210_000)) // three minutes without a poll
	p := s.st.Play
	if len(s.closed) != 0 || !p.Uncertain || !near(p.ListenedMS, 210_000, 1500) {
		t.Fatalf("play %+v", p)
	}
}

func TestAfterDowntimeADifferentTrackClosesTheOldOneAtLastSight(t *testing.T) {
	s := newSim(t)
	s.play(trackA, durA, 0, 30_000)
	last := s.now
	s.at(3*time.Hour, playing(trackB, durB, 90_000))
	a := s.closed[0]
	if a.EndReason != EndGap || !a.Uncertain || !a.EndedAt.Equal(last) || a.Skipped {
		t.Fatalf("A %+v", a)
	}
	b := s.st.Play
	if b.URI != trackB || !b.StartedAt.Equal(s.now.Add(-10*time.Second)) || b.StartProgressMS != 90_000 {
		t.Fatalf("B %+v", b)
	}
}

func TestSameTrackAfterDowntimeIsANewListen(t *testing.T) {
	s := newSim(t)
	s.play(trackA, durA, 0, 150_000)
	s.at(3*time.Hour, playing(trackA, durA, 20_000)) // further back than before: another listen
	if len(s.closed) != 1 || s.closed[0].EndReason != EndGap || s.st.Play.ID == s.closed[0].ID {
		t.Fatalf("closed %+v open %+v", s.closed, s.st.Play)
	}
	// Even with later progress, three hours of "playing" a 200 s track is not one listen.
	s2 := newSim(t)
	s2.play(trackA, durA, 0, 50_000)
	s2.at(3*time.Hour, playing(trackA, durA, 120_000))
	if len(s2.closed) != 1 || s2.closed[0].EndReason != EndGap || s2.st.Play.ID == "ply_1" {
		t.Fatalf("closed %+v open %+v", s2.closed, s2.st.Play)
	}
}

func TestStoppedPlayReopensWhenTheSameTrackContinues(t *testing.T) {
	s := newSim(t)
	s.play(trackA, durA, 0, 40_000)
	s.at(5*time.Second, Obs{})
	s.at(30*time.Second, Obs{}) // closed as stopped
	s.at(10*time.Minute, playing(trackA, durA, 41_000))
	if s.count(PlayReopened) != 1 || s.st.Play.ID != "ply_1" || s.st.Play.Segment != 2 {
		t.Fatalf("effects %v play %+v", s.kinds, s.st.Play)
	}
	// From the start again is a new play.
	s.at(5*time.Second, Obs{})
	s.at(30*time.Second, Obs{})
	s.at(time.Minute, playing(trackA, durA, 1000))
	if s.st.Play.ID == "ply_1" {
		t.Fatal("a restart from the beginning was merged into the old play")
	}
}

func TestDeviceChangeIsReportedOnce(t *testing.T) {
	s := newSim(t)
	s.play(trackA, durA, 0, 10_000)
	o := playing(trackA, durA, 15_000)
	o.DeviceKey = "dev2"
	s.at(5*time.Second, o)
	o.ProgressMS = 20_000
	s.at(5*time.Second, o)
	if s.count(DeviceChanged) != 1 {
		t.Fatalf("effects %v", s.kinds)
	}
	for _, e := range s.fx {
		if e.Kind == DeviceChanged && (e.FromDevice != "dev1" || e.ToDevice != "dev2") {
			t.Fatalf("change %+v", e)
		}
	}
	if s.st.Play.DeviceKey != "dev1" {
		t.Fatal("a play keeps the device it started on")
	}
}

func TestStepDoesNotModifyItsInput(t *testing.T) {
	s := newSim(t)
	s.play(trackA, durA, 0, 10_000)
	before := *s.st.Play
	st := s.st
	Step(s.c, st, playing(trackA, durA, 15_000), s.now.Add(5*time.Second))
	if *st.Play != before {
		t.Fatal("Step changed the caller's play")
	}
}

func TestNextPoll(t *testing.T) {
	st := State{Status: StatusPlaying, Play: &Play{DurationMS: durA, LastProgressMS: 100_000}}
	if d := NextPoll(st, 5*time.Second, 15*time.Second, 30*time.Second, t0); d != 5*time.Second {
		t.Fatalf("playing %s", d)
	}
	st.Play.LastProgressMS = 198_000 // 2 s left: look again right after the end
	if d := NextPoll(st, 5*time.Second, 15*time.Second, 30*time.Second, t0); d != 3500*time.Millisecond {
		t.Fatalf("near the end %s", d)
	}
	st.Play.LastProgressMS = durA
	if d := NextPoll(st, 5*time.Second, 15*time.Second, 30*time.Second, t0); d != 1500*time.Millisecond {
		t.Fatalf("at the end %s", d)
	}
	st.Status = StatusPaused
	if d := NextPoll(st, 5*time.Second, 15*time.Second, 30*time.Second, t0); d != 15*time.Second {
		t.Fatalf("paused %s", d)
	}
	idle := State{Status: StatusIdle, IdleSince: t0}
	if d := NextPoll(idle, 5*time.Second, 15*time.Second, 30*time.Second, t0.Add(time.Minute)); d != 30*time.Second {
		t.Fatalf("idle %s", d)
	}
	if d := NextPoll(idle, 5*time.Second, 15*time.Second, 30*time.Second, t0.Add(11*time.Minute)); d != time.Minute {
		t.Fatalf("long idle %s", d)
	}
}

// clear_queue holds the tracker while it skips through the queue and puts the
// track back where it was: the next poll sees the same track a little further
// on, which is one play, also when the hold outlasted the gap.
func TestSameTrackAtTheSamePositionAfterAHoldIsOnePlay(t *testing.T) {
	for _, hold := range []time.Duration{8 * time.Second, 40 * time.Second} {
		s := newSim(t)
		s.play(trackA, durA, 0, 60_000)
		// It played on 1.5 s until the first skip, then was put back there.
		s.at(hold, playing(trackA, durA, 61_500))
		s.play(trackA, durA, 66_500, 100_000)
		if s.count(PlayOpened) != 1 || len(s.closed) != 0 || s.st.Play.Seeks != 0 || s.st.Play.Uncertain {
			t.Fatalf("hold %v: opened %d, closed %d, play %+v", hold, s.count(PlayOpened), len(s.closed), s.st.Play)
		}
		// Up to 61.5 s, then from there to 96.5 s: what was heard, the hold not counted.
		if got := s.st.Play.ListenedMS; got != 96_500 {
			t.Fatalf("hold %v: listened %d", hold, got)
		}
	}
	// Paused before and after: still one play, nothing listened meanwhile.
	s := newSim(t)
	s.play(trackA, durA, 0, 60_000)
	s.at(time.Second, pausedAt(trackA, durA, 60_000))
	s.at(8*time.Second, pausedAt(trackA, durA, 60_000))
	if s.count(PlayOpened) != 1 || len(s.closed) != 0 || s.st.Play.ListenedMS > 61_000 {
		t.Fatalf("paused: %+v", s.st.Play)
	}
}
