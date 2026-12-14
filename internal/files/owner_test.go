package files

import (
	"context"
	"testing"
)

// only the person who started an upload can resume it or send to it
func TestUploadOwner(t *testing.T) {
	dir := t.TempDir()
	u := newUploads(nil, &fakeJobs{}, func(context.Context, string) {})
	id, _, err := u.open(wanted{Dir: dir, Files: []*piece{{Name: "a.txt", Size: 3, Modified: 1}}, by: "ann"})
	if err != nil || id == "" {
		t.Fatal(id, err)
	}
	if b, _ := u.lookup(id, "0", "ann", false); b == nil {
		t.Error("owner")
	}
	if b, _ := u.lookup(id, "0", "bob", false); b != nil {
		t.Error("someone else")
	}
	if b, _ := u.lookup(id, "0", "root", true); b != nil {
		t.Error("an admin doesn't send to others' uploads")
	}
	if _, _, err := u.open(wanted{Batch: id, Files: []*piece{{Name: "a.txt", Size: 3, Modified: 1}}, by: "bob"}); err != errFinished {
		t.Error("resumed by someone else", err)
	}
	// the same file chosen by someone else starts its own batch instead of joining ann's
	other, _, err := u.open(wanted{Dir: dir, Files: []*piece{{Name: "a.txt", Size: 3, Modified: 1}}, by: "bob"})
	if err != nil || other == id {
		t.Error("joined", other, err)
	}
	if _, _, err := u.open(wanted{Batch: id, Files: []*piece{{Name: "a.txt", Size: 3, Modified: 1}}, by: "ann"}); err != nil {
		t.Error("resumed by owner", err)
	}
	// batches from before uploads noted who started them count as the administrators'
	u.list[0].By = ""
	if b, _ := u.lookup(id, "0", "root", true); b == nil {
		t.Error("old batch")
	}
	if b, _ := u.lookup(id, "0", "bob", false); b != nil {
		t.Error("old batch, member")
	}
}
