package inbox

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSavePendingDone(t *testing.T) {
	dir := t.TempDir()
	in, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}

	second := Delivery{ID: "b-2", Event: "push", Body: []byte(`{"n":2}`), ReceivedAt: 20}
	first := Delivery{ID: "a-1", Event: "push", Body: []byte(`{"n":1}`), ReceivedAt: 10}
	for _, d := range []Delivery{second, first} {
		if err := in.Save(d); err != nil {
			t.Fatal(err)
		}
	}
	// A redelivery with the same ID keeps the first copy.
	if err := in.Save(Delivery{ID: "a-1", Body: []byte("changed"), ReceivedAt: 99}); err != nil {
		t.Fatal(err)
	}
	// A crash mid-write leaves a .tmp file; it must be ignored.
	if err := os.WriteFile(filepath.Join(dir, "c-3.json.tmp"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}

	pending, err := in.Pending()
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 2 || pending[0].ID != "a-1" || string(pending[0].Body) != `{"n":1}` {
		t.Fatalf("pending = %+v", pending)
	}

	if err := in.Done("a-1"); err != nil {
		t.Fatal(err)
	}
	if err := in.Done("a-1"); err != nil {
		t.Fatalf("Done twice: %v", err)
	}
	if pending, _ := in.Pending(); len(pending) != 1 || pending[0].ID != "b-2" {
		t.Fatalf("after Done, pending = %+v", pending)
	}
}

func TestRejectsUnsafeIDs(t *testing.T) {
	in, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", "../etc/passwd", "a/b", "x y"} {
		if err := in.Save(Delivery{ID: id}); err == nil {
			t.Errorf("Save(%q) should fail", id)
		}
		if err := in.Done(id); err == nil {
			t.Errorf("Done(%q) should fail", id)
		}
	}
}
