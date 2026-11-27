package flashcards

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"
)

// These tests use the Store surface that state_test.go declares.

func TestStoreWritesNewState(t *testing.T) {
	s, v := stStore(t)

	if _, err := s.Load("fc-cccccccccc"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Load of a missing state = %v, want an error that matches os.ErrNotExist", err)
	}

	want := PageState{ID: "fc-cccccccccc", Path: "Deck/One.md", Cards: map[string]CardRecord{
		"c1": stRecord(1, 5),
		"c2": stRecord(3),
	}}
	if err := s.Save(want); err != nil {
		t.Fatal(err)
	}

	ids, err := v.ListFlashcardStates()
	if err != nil || len(ids) != 1 || ids[0] != "fc-cccccccccc" {
		t.Fatalf("ListFlashcardStates = %v, %v; want [fc-cccccccccc]", ids, err)
	}
	raw, err := v.ReadFlashcardState("fc-cccccccccc")
	if err != nil {
		t.Fatal(err)
	}
	var top struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(raw, &top); err != nil || top.Version != 1 {
		t.Fatalf("version = %d, %v; want 1\n%s", top.Version, err, raw)
	}

	got, err := s.Load("fc-cccccccccc")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != want.ID || got.Path != want.Path || len(got.Cards) != 2 {
		t.Fatalf("Load = %+v, want id %q, path %q and 2 cards", got, want.ID, want.Path)
	}
	for key, w := range want.Cards {
		g, ok := got.Cards[key]
		if !ok {
			t.Errorf("card %q is missing after the round trip", key)
			continue
		}
		if g.State.Phase != w.State.Phase || !g.State.Due.Equal(w.State.Due) ||
			!g.State.LastReview.Equal(w.State.LastReview) || g.State.Reps != w.State.Reps ||
			g.State.Lapses != w.State.Lapses || g.State.Stability != w.State.Stability ||
			g.State.Difficulty != w.State.Difficulty || g.State.ScheduledDays != w.State.ScheduledDays ||
			g.State.RemainingSteps != w.State.RemainingSteps {
			t.Errorf("card %q state = %+v, want %+v", key, g.State, w.State)
		}
		if !stSameTimes(stReviews(g.Log), stReviews(w.Log)) {
			t.Errorf("card %q log times = %v, want %v", key, stReviews(g.Log), stReviews(w.Log))
			continue
		}
		for i := range w.Log {
			if g.Log[i].Grade != w.Log[i].Grade || !g.Log[i].Due.Equal(w.Log[i].Due) ||
				g.Log[i].Stability != w.Log[i].Stability || g.Log[i].Phase != w.Log[i].Phase {
				t.Errorf("card %q log entry %d = %+v, want %+v", key, i, g.Log[i], w.Log[i])
			}
		}
	}

	if err := s.Save(PageState{ID: "../x", Path: "a.md", Cards: map[string]CardRecord{"front": stRecord(1)}}); err == nil {
		t.Error("Save with an id that is not safe gave no error")
	}
}

func TestLogKeepsTwentyNewest(t *testing.T) {
	s, _ := stStore(t)
	const id = "fc-dddddddddd"

	// Each grade loads the file, adds one entry, and saves, as a review does.
	for n := 1; n <= 25; n++ {
		var held CardRecord
		loaded, err := s.Load(id)
		if err == nil {
			held = loaded.Cards["front"]
		} else if !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		next := stRecord(n)
		held.State = next.State
		held.Log = append(held.Log, next.Log...)
		if err := s.Save(PageState{ID: id, Path: "a.md", Cards: map[string]CardRecord{"front": held}}); err != nil {
			t.Fatalf("grade %d: %v", n, err)
		}
	}

	got, err := s.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	log := got.Cards["front"].Log
	if len(log) != 20 {
		t.Fatalf("the log has %d entries, want 20", len(log))
	}
	if want := stHours(6, 25); !stSameTimes(stReviews(log), want) {
		t.Errorf("log times = %v, want the 20 newest in time order %v", stReviews(log), want)
	}
	if !got.Cards["front"].State.LastReview.Equal(stReview(25)) {
		t.Errorf("last review = %v, want %v", got.Cards["front"].State.LastReview, stReview(25))
	}
}

func TestLogKeepsTwentyNewestInOneSave(t *testing.T) {
	s, _ := stStore(t)
	var hours []int
	for n := 1; n <= 25; n++ {
		hours = append(hours, n)
	}
	if err := s.Save(PageState{ID: "fc-eeeeeeeeee", Path: "a.md", Cards: map[string]CardRecord{"front": stRecord(hours...)}}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load("fc-eeeeeeeeee")
	if err != nil {
		t.Fatal(err)
	}
	if want := stHours(6, 25); !stSameTimes(stReviews(got.Cards["front"].Log), want) {
		t.Errorf("log times = %v, want %v", stReviews(got.Cards["front"].Log), want)
	}
}

func TestMergeKeepsLaterReviewOfOtherCard(t *testing.T) {
	const id = "fc-ffffffffff"
	s, v := stStore(t)
	other := NewStore(v)

	// zn holds an old copy of both cards.
	stale := PageState{ID: id, Path: "a.md", Cards: map[string]CardRecord{
		"front": stRecord(1),
		"back":  stRecord(1),
	}}
	if err := s.Save(stale); err != nil {
		t.Fatal(err)
	}
	// Another client writes a later review for card A in the same file.
	onDisk, err := other.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	onDisk.Cards["front"] = stRecord(1, 30)
	if err := other.Save(onDisk); err != nil {
		t.Fatal(err)
	}
	// The user grades card B. zn still holds the old copy of card A.
	stale.Cards["back"] = stRecord(1, 10)
	if err := s.Save(stale); err != nil {
		t.Fatal(err)
	}

	got, err := s.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	a, b := got.Cards["front"], got.Cards["back"]
	if !a.State.LastReview.Equal(stReview(30)) || a.State.Reps != 2 {
		t.Errorf("card A state = %+v, want the later review at %v with 2 reps", a.State, stReview(30))
	}
	if want := []time.Time{stReview(1), stReview(30)}; !stSameTimes(stReviews(a.Log), want) {
		t.Errorf("card A log = %v, want %v", stReviews(a.Log), want)
	}
	if !b.State.LastReview.Equal(stReview(10)) {
		t.Errorf("card B last review = %v, want %v", b.State.LastReview, stReview(10))
	}
	if want := []time.Time{stReview(1), stReview(10)}; !stSameTimes(stReviews(b.Log), want) {
		t.Errorf("card B log = %v, want %v", stReviews(b.Log), want)
	}
}

func TestMergeLogsByTimeWithinCap(t *testing.T) {
	const id = "fc-gggggggggg"
	s, v := stStore(t)
	other := NewStore(v)

	// The file holds the even hours 0 to 22. zn holds the odd hours 1 to 23
	// and the entry of hour 22, which is the same entry as in the file.
	var even, odd []int
	for h := 0; h <= 22; h += 2 {
		even = append(even, h)
	}
	for h := 1; h <= 23; h += 2 {
		odd = append(odd, h)
	}
	odd = append(odd, 22)
	if err := other.Save(PageState{ID: id, Path: "a.md", Cards: map[string]CardRecord{"front": stRecord(even...)}}); err != nil {
		t.Fatal(err)
	}
	mine := stRecord(odd...)
	mine.State = stRecord(23).State
	if err := s.Save(PageState{ID: id, Path: "a.md", Cards: map[string]CardRecord{"front": mine}}); err != nil {
		t.Fatal(err)
	}

	got, err := s.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	log := got.Cards["front"].Log
	// 24 distinct entries: the hours 0 to 23. The cap keeps the newest 20.
	if want := stHours(4, 23); !stSameTimes(stReviews(log), want) {
		t.Errorf("log times = %v, want %v", stReviews(log), want)
	}
	if !got.Cards["front"].State.LastReview.Equal(stReview(23)) {
		t.Errorf("last review = %v, want %v", got.Cards["front"].State.LastReview, stReview(23))
	}
}

func TestUnknownVersionIsNotReadOrWritten(t *testing.T) {
	const id = "fc-hhhhhhhhhh"
	s, v := stStore(t)
	original := []byte(`{"version":2,"id":"fc-hhhhhhhhhh","path":"a.md","cards":{"front":{"future":true}}}`)
	if err := v.WriteFlashcardState(id, original); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Load(id); !errors.Is(err, ErrUnknownVersion) {
		t.Errorf("Load of version 2 = %v, want ErrUnknownVersion", err)
	}
	err := s.Save(PageState{ID: id, Path: "a.md", Cards: map[string]CardRecord{"front": stRecord(1)}})
	if !errors.Is(err, ErrUnknownVersion) {
		t.Errorf("Save over version 2 = %v, want ErrUnknownVersion", err)
	}
	after, err := v.ReadFlashcardState(id)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, original) {
		t.Errorf("the file changed:\n got %s\nwant %s", after, original)
	}
}
