package tasks

import (
	"context"
	"errors"
	"io/fs"
	"reflect"
	"testing"
)

func TestParse(t *testing.T) {
	ts, err := parse([]byte(`[
	 {"n":1,"raw":"(A) 2026-01-10 Rever isto +beads @waiting due:2026-01-15 src:abc-1.2 src:abc-mol-x src:abc-1.2 t:2026-01-12","done":false,"priority":"A","due":"2026-01-15","t":"2026-01-12","completed":null},
	 {"n":2,"raw":"x 2026-01-11 2026-01-10 Feita abc-9 \u001b[31m","done":true,"priority":null}]`))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"abc-1.2", "abc-mol-x"}; !reflect.DeepEqual(ts[0].BeadIDs, want) {
		t.Errorf("ids = %v, want %v", ts[0].BeadIDs, want)
	}
	if want := "Rever isto +beads @waiting"; ts[0].Text != want {
		t.Errorf("text = %q, want %q", ts[0].Text, want)
	}
	if ts[1].BeadIDs != nil {
		t.Errorf("an id in the text is not a link: %v", ts[1].BeadIDs)
	}
	if want := "Feita abc-9 [31m"; ts[1].Text != want {
		t.Errorf("text = %q, want %q", ts[1].Text, want)
	}
}

func TestLoadRefusesMissingFile(t *testing.T) {
	if _, err := Load(context.Background(), t.TempDir()); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want not exist (tuxedo would show its sample)", err)
	}
}

func TestSort(t *testing.T) {
	ts := []Task{{N: 1, Done: true, Finished: "2026-01-01"}, {N: 2}, {N: 3, Priority: "B"}, {N: 4, Done: true, Finished: "2026-02-01"}, {N: 5, Priority: "A"}}
	Sort(ts)
	var got []int
	for _, x := range ts {
		got = append(got, x.N)
	}
	if want := []int{5, 3, 2, 4, 1}; !reflect.DeepEqual(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}

func TestFindFollowsEditedLine(t *testing.T) {
	old := Task{N: 3, Raw: "(A) foo src:a-1", Text: "foo", BeadIDs: []string{"a-1"}}
	ts := []Task{{N: 1, Raw: "bar", Text: "bar"}, {N: 2, Raw: "x 2026-01-01 foo src:a-1", Text: "foo", BeadIDs: []string{"a-1"}, Done: true}}
	if i := Find(ts, old); i != 1 {
		t.Errorf("completed task: got %d, want 1", i)
	}
	if i := Find(ts[:1], old); i != -1 {
		t.Errorf("deleted task: got %d, want -1", i)
	}
}
