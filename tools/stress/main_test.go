package main

import (
	"strings"
	"testing"
)

func TestCollect(t *testing.T) {
	stream := strings.Join([]string{
		`{"Action":"run","Package":"p/a","Test":"TestGood"}`,
		`{"Action":"output","Package":"p/a","Test":"TestGood","Output":"fine\n"}`,
		`{"Action":"pass","Package":"p/a","Test":"TestGood"}`,
		`{"Action":"output","Package":"p/a","Test":"TestBad","Output":"WARNING: DATA RACE\n"}`,
		`{"Action":"output","Package":"p/a","Test":"TestBad/sub","Output":"sub said no\n"}`,
		`{"Action":"fail","Package":"p/a","Test":"TestBad/sub"}`,
		`{"Action":"fail","Package":"p/a","Test":"TestBad"}`,
		`{"Action":"fail","Package":"p/a"}`,
		`{"Action":"output","Package":"p/b","Test":"TestHangs","Output":"waiting\n"}`,
		`{"Action":"output","Package":"p/b","Output":"panic: test timed out after 30m\n"}`,
		`{"Action":"fail","Package":"p/b"}`,
		`{"Action":"pass","Package":"p/c"}`,
	}, "\n")
	got := collect(strings.NewReader(stream))
	if len(got) != 2 {
		t.Fatalf("results = %d, want the failed subtest and the timed-out package: %+v", len(got), got)
	}
	if got[0].test != "TestBad/sub" || !strings.Contains(got[0].output, "sub said no") {
		t.Errorf("first = %+v", got[0])
	}
	if got[1].pkg != "p/b" || got[1].test != "" || !strings.Contains(got[1].output, "timed out") ||
		!strings.Contains(got[1].output, "still running when the package failed: TestHangs") || !strings.Contains(got[1].output, "waiting") {
		t.Errorf("second = %+v", got[1])
	}
}

func TestCollectBuildError(t *testing.T) {
	got := collect(strings.NewReader("# p/a\n./x.go:1: undefined: y\nFAIL\tp/a [build failed]\n"))
	if len(got) != 1 || !strings.Contains(got[0].output, "undefined: y") {
		t.Fatalf("results = %+v", got)
	}
}

func TestGoTestArgs(t *testing.T) {
	got := strings.Join(goTestArgs(options{count: 1, timeout: "30m", race: true, run: "^TestX$", parallel: 2, pkgs: []string{"./internal/app"}}, 42), " ")
	want := "test -json -count=1 -shuffle=42 -timeout 30m -race -run ^TestX$ -p=2 ./internal/app"
	if got != want {
		t.Errorf("args = %q, want %q", got, want)
	}
}
