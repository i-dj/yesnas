package security

import (
	"fmt"
	"testing"
	"time"

	"yesnas/internal/files"
	"yesnas/internal/shares"
)

func TestJudge(t *testing.T) {
	now := time.Now()
	var list []op
	for i := range 25 {
		list = append(list, op{at: now, from: fmt.Sprintf("/s/a%d.jpg", i), to: fmt.Sprintf("/s/a%d.jpg.xyz", i)})
	}
	if judge(list[:5], list[4]) != "" {
		t.Error("too early")
	}
	if judge(list, list[24]) == "" {
		t.Error("missed")
	}
	// normal tidying: renamed but the extension is unchanged
	var tidy []op
	for i := range 100 {
		tidy = append(tidy, op{at: now, from: fmt.Sprintf("/s/IMG_%d.jpg", i), to: fmt.Sprintf("/s/2026/%d.jpg", i)})
	}
	if judge(tidy, tidy[99]) != "" {
		t.Error("false alarm")
	}
	if judge(nil, op{at: now, from: "/s/" + shares.Decoys[0]}) == "" {
		t.Error("decoy")
	}
	if !public("8.8.8.8") || public("192.168.1.2") || public("127.0.0.1") {
		t.Error("public")
	}
}

func TestParse(t *testing.T) {
	s := &Service{Shared: func() []files.Place { return []files.Place{{Name: "Photos", Path: "/mnt/p/Photos"}} }}
	x, ip, ok := s.parse("dj|10.0.0.2|Photos|renameat|ok|/mnt/p/Photos/a.jpg|/mnt/p/Photos/a.jpg.locked")
	if !ok || ip != "10.0.0.2" || x.from != "/mnt/p/Photos/a.jpg" || x.to != "/mnt/p/Photos/a.jpg.locked" {
		t.Fatalf("absolute: %+v %v", x, ok)
	}
	if x, _, ok := s.parse("dj|10.0.0.2|Photos|unlinkat|ok|sub/b.doc"); !ok || x.from != "/mnt/p/Photos/sub/b.doc" {
		t.Fatalf("relative: %+v %v", x, ok)
	}
	if _, _, ok := s.parse("dj|10.0.0.2|Photos|unlinkat|ok|/etc/passwd"); ok {
		t.Fatal("outside the share")
	}
	if _, _, ok := s.parse("dj|10.0.0.2|Other|unlinkat|ok|/mnt/p/Photos/a"); ok {
		t.Fatal("unknown share")
	}
}
