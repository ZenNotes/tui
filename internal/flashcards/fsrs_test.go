package flashcards

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"
)

// These tests check the FSRS scheduler through zn's own interface only. The
// expected values are fixed numbers. They come from the reference results of
// go-fsrs v4.0.0 for the same inputs, so no test imports the library.
//
// The tests need this surface in package flashcards:
//
//	type Grade, constants GradeAgain, GradeHard, GradeGood, GradeEasy
//	type Phase, constants PhaseNew, PhaseLearning, PhaseReview, PhaseRelearning
//	type CardState with the fields Phase, Due, LastReview, Reps, Lapses,
//	    Stability, Difficulty, ScheduledDays and RemainingSteps
//	type LogEntry
//	type Scheduler interface {
//	    Next(state CardState, grade Grade, now time.Time) (CardState, LogEntry, error)
//	}
//	func NewFSRS(FSRSSettings) Scheduler
//	func newFSRSWithoutFuzz(FSRSSettings) Scheduler // for the reference replay only

// refStart is the fixed time of every reference sequence.
var refStart = time.Date(2022, 11, 29, 12, 30, 0, 0, time.UTC)

// refStep is one grade of a reference sequence. The times are seconds after
// refStart. The grade is given at the time "at", and the other fields hold the
// state after the grade.
type refStep struct {
	grade      Grade
	at         int64
	phase      Phase
	days       int
	reps       int
	lapses     int
	remaining  int
	stability  float64
	difficulty float64
	due        int64
}

func at(seconds int64) time.Time {
	return refStart.Add(time.Duration(seconds) * time.Second)
}

func round4(x float64) float64 { return math.Round(x*1e4) / 1e4 }

// replay gives each grade of the steps to the scheduler and compares the
// result with the reference. The card state goes from one grade to the next.
// When checkDays is false, the test does not compare the scheduled days.
func replay(t *testing.T, s Scheduler, steps []refStep, checkDays bool) []CardState {
	t.Helper()
	state := CardState{Phase: PhaseNew}
	var states []CardState
	for i, want := range steps {
		now := at(want.at)
		next, _, err := s.Next(state, want.grade, now)
		if err != nil {
			t.Fatalf("grade %d: unexpected error: %v", i+1, err)
		}
		if next.Phase != want.phase {
			t.Errorf("grade %d: phase is %v, want %v", i+1, next.Phase, want.phase)
		}
		if wantDue := at(want.due); !next.Due.Equal(wantDue) {
			t.Errorf("grade %d: due is %v, want %v", i+1, next.Due.UTC(), wantDue)
		}
		if !next.LastReview.Equal(now) {
			t.Errorf("grade %d: last review is %v, want %v", i+1, next.LastReview.UTC(), now)
		}
		if int(next.Reps) != want.reps {
			t.Errorf("grade %d: reps is %d, want %d", i+1, int(next.Reps), want.reps)
		}
		if int(next.Lapses) != want.lapses {
			t.Errorf("grade %d: lapses is %d, want %d", i+1, int(next.Lapses), want.lapses)
		}
		if int(next.RemainingSteps) != want.remaining {
			t.Errorf("grade %d: remaining steps is %d, want %d", i+1, int(next.RemainingSteps), want.remaining)
		}
		if checkDays && int(next.ScheduledDays) != want.days {
			t.Errorf("grade %d: scheduled days is %d, want %d", i+1, int(next.ScheduledDays), want.days)
		}
		if got := round4(float64(next.Stability)); got != want.stability {
			t.Errorf("grade %d: stability is %v, want %v", i+1, got, want.stability)
		}
		if got := round4(float64(next.Difficulty)); got != want.difficulty {
			t.Errorf("grade %d: difficulty is %v, want %v", i+1, got, want.difficulty)
		}
		states = append(states, next)
		state = next
	}
	return states
}

func fsrsDefaults() FSRSSettings { return DefaultSettings().FSRS }

// The 13-grade sequence of the go-fsrs v4.0.0 reference, with the fuzz off.
var refNoFuzz = []refStep{
	{GradeGood, 0, PhaseLearning, 0, 1, 0, 1, 2.3065, 2.1181, 600},
	{GradeGood, 600, PhaseReview, 2, 2, 0, 0, 2.3065, 2.1112, 173400},
	{GradeGood, 173400, PhaseReview, 11, 3, 0, 0, 10.9710, 2.1043, 1123800},
	{GradeGood, 1123800, PhaseReview, 46, 4, 0, 0, 46.3169, 2.0975, 5098200},
	{GradeGood, 5098200, PhaseReview, 163, 5, 0, 0, 162.9998, 2.0906, 19181400},
	{GradeGood, 19181400, PhaseReview, 498, 6, 0, 0, 497.8766, 2.0837, 62208600},
	{GradeAgain, 62208600, PhaseRelearning, 0, 7, 1, 1, 6.8904, 7.3832, 62209200},
	{GradeAgain, 62209200, PhaseRelearning, 0, 8, 1, 1, 2.1546, 9.1251, 62209800},
	{GradeGood, 62209800, PhaseReview, 2, 9, 1, 0, 2.1546, 9.1112, 62382600},
	{GradeGood, 62382600, PhaseReview, 4, 10, 1, 0, 3.9831, 9.0973, 62728200},
	{GradeGood, 62728200, PhaseReview, 7, 11, 1, 0, 7.2363, 9.0835, 63333000},
	{GradeGood, 63333000, PhaseReview, 12, 12, 1, 0, 12.4830, 9.0696, 64369800},
	{GradeGood, 64369800, PhaseReview, 21, 13, 1, 0, 20.7704, 9.0558, 66184200},
}

// The same grades with the fuzz on. The intervals of 2.5 days or more change.
var refFuzzOn = []refStep{
	{GradeGood, 0, PhaseLearning, 0, 1, 0, 1, 2.3065, 2.1181, 600},
	{GradeGood, 600, PhaseReview, 2, 2, 0, 0, 2.3065, 2.1112, 173400},
	{GradeGood, 173400, PhaseReview, 11, 3, 0, 0, 10.9710, 2.1043, 1123800},
	{GradeGood, 1123800, PhaseReview, 50, 4, 0, 0, 46.3169, 2.0975, 5443800},
	{GradeGood, 5443800, PhaseReview, 175, 5, 0, 0, 170.1051, 2.0906, 20563800},
	{GradeGood, 20563800, PhaseReview, 500, 6, 0, 0, 524.1877, 2.0837, 63763800},
	{GradeAgain, 63763800, PhaseRelearning, 0, 7, 1, 1, 6.9697, 7.3832, 63764400},
	{GradeAgain, 63764400, PhaseRelearning, 0, 8, 1, 1, 2.1778, 9.1251, 63765000},
	{GradeGood, 63765000, PhaseReview, 2, 9, 1, 0, 2.1778, 9.1112, 63937800},
	{GradeGood, 63937800, PhaseReview, 5, 10, 1, 0, 4.0083, 9.0973, 64369800},
	{GradeGood, 64369800, PhaseReview, 8, 11, 1, 0, 7.8112, 9.0835, 65061000},
	{GradeGood, 65061000, PhaseReview, 14, 12, 1, 0, 13.6363, 9.0696, 66270600},
	{GradeGood, 66270600, PhaseReview, 24, 13, 1, 0, 22.9871, 9.0558, 68344200},
}

func TestFSRSReplaysLibraryReferenceSequences(t *testing.T) {
	first := replay(t, newFSRSWithoutFuzz(fsrsDefaults()), refNoFuzz, true)
	second := replay(t, newFSRSWithoutFuzz(fsrsDefaults()), refNoFuzz, true)
	if !reflect.DeepEqual(first, second) {
		t.Errorf("two replays of the same grades gave different states:\n%v\n%v", first, second)
	}
}

func TestFSRSIsDeterministic(t *testing.T) {
	// A card in the review phase, so that the fuzz acts on the next interval.
	state := CardState{
		Phase:          PhaseReview,
		Due:            at(173400),
		LastReview:     at(600),
		Reps:           2,
		Stability:      10.971,
		Difficulty:     2.1043,
		ScheduledDays:  11,
		RemainingSteps: 0,
	}
	now := at(1123800)
	a, entryA, errA := NewFSRS(fsrsDefaults()).Next(state, GradeGood, now)
	b, entryB, errB := NewFSRS(fsrsDefaults()).Next(state, GradeGood, now)
	if errA != nil || errB != nil {
		t.Fatalf("unexpected errors: %v, %v", errA, errB)
	}
	if !a.Due.Equal(b.Due) {
		t.Errorf("the same inputs gave two due points: %v and %v", a.Due, b.Due)
	}
	if !reflect.DeepEqual(a, b) || !reflect.DeepEqual(entryA, entryB) {
		t.Errorf("the same inputs gave two results:\n%v %v\n%v %v", a, entryA, b, entryB)
	}
	// One scheduler gives the same result for the same inputs each time.
	s := NewFSRS(fsrsDefaults())
	c, _, _ := s.Next(state, GradeGood, now)
	d, _, _ := s.Next(state, GradeGood, now)
	if !reflect.DeepEqual(c, d) || !reflect.DeepEqual(a, c) {
		t.Errorf("a repeat call changed the result:\n%v\n%v\n%v", a, c, d)
	}
}

func TestFSRSFirstGoodMatchesLibrary(t *testing.T) {
	steps := []refStep{
		{GradeGood, 0, PhaseLearning, 0, 1, 0, 1, 2.3065, 2.1181, 600},
	}
	replay(t, NewFSRS(fsrsDefaults()), steps, true)
}

func TestFSRSTurnsFuzzOn(t *testing.T) {
	states := replay(t, NewFSRS(fsrsDefaults()), refFuzzOn, true)
	if len(states) != len(refFuzzOn) {
		t.Fatalf("got %d states, want %d", len(states), len(refFuzzOn))
	}
	// The fourth grade has an interval of 46 days with no fuzz. The fuzz on
	// moves the due point.
	if want := at(refNoFuzz[3].due); states[3].Due.Equal(want) {
		t.Errorf("the due point %v is the same as with no fuzz", states[3].Due.UTC())
	}
}

func TestFSRSUsesTwentyOneWeights(t *testing.T) {
	settings := fsrsDefaults()
	settings.Weights = []float64{0.4, 1.4, 3.4, 12.0, 5.0, 1.0, 1.0, 0.01, 1.5, 0.2, 1.0,
		1.8, 0.1, 0.3, 1.5, 0.3, 2.5, 0.5, 0.2, 0.1, 0.2}
	steps := []refStep{
		{GradeEasy, 0, PhaseReview, 12, 1, 0, 0, 12.0000, 1.0000, 1036800},
		{GradeGood, 1036800, PhaseReview, 46, 2, 0, 0, 46.4098, 1.0000, 5011200},
		{GradeGood, 5011200, PhaseReview, 147, 3, 0, 0, 147.2512, 1.0000, 17712000},
	}
	replay(t, newFSRSWithoutFuzz(settings), steps, true)

	// The default weights give another result for the same grades.
	other := []refStep{
		{GradeEasy, 0, PhaseReview, 8, 1, 0, 0, 8.2956, 1.0000, 691200},
	}
	replay(t, newFSRSWithoutFuzz(fsrsDefaults()), other, true)
}

func TestFSRSMigratesSeventeenAndNineteenWeights(t *testing.T) {
	cases := []struct {
		name    string
		weights []float64
		steps   []refStep
	}{
		{
			name: "seventeen",
			weights: []float64{0.4872, 1.4003, 3.7145, 13.8206, 5.1618, 1.2298, 0.8975, 0.031,
				1.6474, 0.1367, 1.0461, 2.1072, 0.0793, 0.3246, 1.587, 0.2272, 2.8755},
			steps: []refStep{
				{GradeEasy, 0, PhaseReview, 14, 1, 0, 0, 13.8206, 3.9320, 1209600},
				{GradeGood, 1209600, PhaseReview, 53, 2, 0, 0, 53.3480, 3.9320, 5788800},
				{GradeGood, 5788800, PhaseReview, 178, 3, 0, 0, 178.0005, 3.9320, 21168000},
			},
		},
		{
			name: "nineteen",
			weights: []float64{0.40255, 1.18385, 3.173, 15.69105, 7.1949, 0.5345, 1.4604, 0.0046,
				1.54575, 0.1192, 1.01925, 1.9395, 0.11, 0.29605, 2.2698, 0.2315, 2.9898,
				0.51655, 0.6621},
			steps: []refStep{
				{GradeEasy, 0, PhaseReview, 16, 1, 0, 0, 15.6911, 3.2245, 1382400},
				{GradeGood, 1382400, PhaseReview, 61, 2, 0, 0, 60.7083, 3.2245, 6652800},
				{GradeGood, 6652800, PhaseReview, 207, 3, 0, 0, 206.9923, 3.2245, 24537600},
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			settings := fsrsDefaults()
			settings.Weights = c.weights
			replay(t, newFSRSWithoutFuzz(settings), c.steps, true)
		})
	}
}

func TestFSRSDefaultSteps(t *testing.T) {
	// The first grade of a new card, for each grade, with the steps 1m and 10m.
	first := []struct {
		name string
		step refStep
	}{
		{"again", refStep{GradeAgain, 0, PhaseLearning, 0, 1, 0, 2, 0.2120, 6.4133, 60}},
		{"hard", refStep{GradeHard, 0, PhaseLearning, 0, 1, 0, 2, 1.2931, 5.1122, 360}},
		{"good", refStep{GradeGood, 0, PhaseLearning, 0, 1, 0, 1, 2.3065, 2.1181, 600}},
		{"easy", refStep{GradeEasy, 0, PhaseReview, 8, 1, 0, 0, 8.2956, 1.0000, 691200}},
	}
	for _, c := range first {
		t.Run(c.name, func(t *testing.T) {
			replay(t, newFSRSWithoutFuzz(fsrsDefaults()), []refStep{c.step}, true)
		})
	}
	// A lapse uses the relearning step 10m.
	lapse := []refStep{
		{GradeGood, 0, PhaseLearning, 0, 1, 0, 1, 2.3065, 2.1181, 600},
		{GradeGood, 600, PhaseReview, 2, 2, 0, 0, 2.3065, 2.1112, 173400},
		{GradeGood, 173400, PhaseReview, 11, 3, 0, 0, 10.9710, 2.1043, 1123800},
		{GradeAgain, 1123800, PhaseRelearning, 0, 4, 1, 1, 1.5390, 7.3900, 1124400},
		{GradeGood, 1124400, PhaseReview, 2, 5, 1, 0, 1.5718, 7.3778, 1297200},
	}
	replay(t, newFSRSWithoutFuzz(fsrsDefaults()), lapse, true)
}

func TestFSRSCustomSteps(t *testing.T) {
	settings := fsrsDefaults()
	settings.LearningSteps = []time.Duration{2 * time.Minute, 15 * time.Minute}
	settings.RelearningSteps = []time.Duration{20 * time.Minute}

	again := []refStep{
		{GradeAgain, 0, PhaseLearning, 0, 1, 0, 2, 0.2120, 6.4133, 120},
	}
	replay(t, newFSRSWithoutFuzz(settings), again, true)

	sequence := []refStep{
		{GradeGood, 0, PhaseLearning, 0, 1, 0, 1, 2.3065, 2.1181, 900},
		{GradeGood, 900, PhaseReview, 2, 2, 0, 0, 2.3065, 2.1112, 173700},
		{GradeGood, 173700, PhaseReview, 11, 3, 0, 0, 10.9710, 2.1043, 1124100},
		{GradeAgain, 1124100, PhaseRelearning, 0, 4, 1, 1, 1.5390, 7.3900, 1125300},
		{GradeGood, 1125300, PhaseReview, 2, 5, 1, 0, 1.5718, 7.3778, 1298100},
	}
	replay(t, newFSRSWithoutFuzz(settings), sequence, true)
}

func TestFSRSEmptyStepsGraduateAtOnce(t *testing.T) {
	steps := []refStep{
		{GradeGood, 0, PhaseReview, 2, 1, 0, 0, 2.3065, 2.1181, 172800},
		{GradeAgain, 172800, PhaseReview, 1, 2, 1, 0, 0.6076, 7.3945, 259200},
		{GradeGood, 259200, PhaseReview, 3, 3, 1, 0, 2.4004, 7.3823, 518400},
	}

	empty := fsrsDefaults()
	empty.LearningSteps = []time.Duration{}
	empty.RelearningSteps = []time.Duration{}
	replay(t, newFSRSWithoutFuzz(empty), steps, true)

	// The same lists as ParseSettings reads them from vault.json.
	var raw map[string]any
	text := `{"flashcards":{"fsrs":{"learningSteps":[],"relearningSteps":[]}}}`
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		t.Fatal(err)
	}
	parsed, problems := ParseSettings(raw)
	if len(problems) != 0 {
		t.Fatalf("empty step lists gave problems: %v", problems)
	}
	replay(t, newFSRSWithoutFuzz(parsed.FSRS), steps, true)
}

func TestFSRSDueComesFromCardDue(t *testing.T) {
	const day = 24 * 3600

	// The maximum interval is 1 day. The library sets the scheduled days to 2
	// for the second Good, but its due point is 1 day after the review.
	one := fsrsDefaults()
	one.MaximumIntervalDays = 1
	oneDay := []refStep{
		{GradeEasy, 0, PhaseReview, 1, 1, 0, 0, 8.2956, 1.0000, 1 * day},
		{GradeGood, 1 * day, PhaseReview, 2, 2, 0, 0, 13.4851, 1.0000, 2 * day},
		{GradeGood, 2 * day, PhaseReview, 2, 3, 0, 0, 18.3763, 1.0000, 3 * day},
	}
	states := replay(t, newFSRSWithoutFuzz(one), oneDay, false)
	for i, s := range states {
		if got := s.Due.Sub(s.LastReview); got != 24*time.Hour {
			t.Errorf("grade %d: due is %v after the review, want 24h", i+1, got)
		}
	}

	// The maximum interval is 30 days, and the interval of the library is 31.
	thirty := fsrsDefaults()
	thirty.MaximumIntervalDays = 30
	capped := []refStep{
		{GradeGood, 0, PhaseLearning, 0, 1, 0, 1, 2.3065, 2.1181, 600},
		{GradeGood, 600, PhaseReview, 2, 2, 0, 0, 2.3065, 2.1112, 173400},
		{GradeGood, 173400, PhaseReview, 11, 3, 0, 0, 10.9710, 2.1043, 1123800},
		{GradeGood, 1123800, PhaseReview, 31, 4, 0, 0, 46.3169, 2.0975, 3715800},
		{GradeGood, 3715800, PhaseReview, 31, 5, 0, 0, 130.9981, 2.0906, 6307800},
		{GradeGood, 6307800, PhaseReview, 31, 6, 0, 0, 214.4691, 2.0837, 8899800},
	}
	states = replay(t, newFSRSWithoutFuzz(thirty), capped, false)
	for i, s := range states[3:] {
		if got := s.Due.Sub(s.LastReview); got != 30*24*time.Hour {
			t.Errorf("grade %d: due is %v after the review, want 720h", i+4, got)
		}
	}
}

func TestFSRSSendsRatingsOneToFour(t *testing.T) {
	// Each grade gives its own result, so zn maps the four grades to four
	// different library ratings.
	cases := []struct {
		name string
		step refStep
	}{
		{"again", refStep{GradeAgain, 0, PhaseLearning, 0, 1, 0, 2, 0.2120, 6.4133, 60}},
		{"hard", refStep{GradeHard, 0, PhaseLearning, 0, 1, 0, 2, 1.2931, 5.1122, 360}},
		{"good", refStep{GradeGood, 0, PhaseLearning, 0, 1, 0, 1, 2.3065, 2.1181, 600}},
		{"easy", refStep{GradeEasy, 0, PhaseReview, 8, 1, 0, 0, 8.2956, 1.0000, 691200}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			replay(t, newFSRSWithoutFuzz(fsrsDefaults()), []refStep{c.step}, true)
		})
	}

	// A grade that is not one of the four gives an error. The library rating
	// Manual (0) is one of these.
	s := NewFSRS(fsrsDefaults())
	for _, g := range []Grade{0, 5, 100} {
		state := CardState{Phase: PhaseNew}
		if _, _, err := s.Next(state, g, refStart); err == nil {
			t.Errorf("grade %d: got no error", int(g))
		}
	}
}
