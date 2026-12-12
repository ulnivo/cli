package progress

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestBytes(t *testing.T) {
	cases := map[int64]string{0: "0 B", 1023: "1023 B", 1024: "1.0 KiB", 1536: "1.5 KiB", 5 << 20: "5.0 MiB", 3 << 30: "3.0 GiB"}
	for in, want := range cases {
		if got := Bytes(in); got != want {
			t.Errorf("Bytes(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestDuration(t *testing.T) {
	cases := map[time.Duration]string{4 * time.Second: "4s", 65 * time.Second: "1m05s", 2*time.Hour + 3*time.Minute: "2h03m"}
	for in, want := range cases {
		if got := Duration(in); got != want {
			t.Errorf("Duration(%s) = %q, want %q", in, got, want)
		}
	}
}

func TestPrintableAndShorten(t *testing.T) {
	if got := Printable("a\x1b[31mb\u202ec"); strings.ContainsAny(got, "\x1b\u202e") {
		t.Errorf("control characters left in %q", got)
	}
	if got := Shorten("abcdefghij", 6); got != "abc..." {
		t.Errorf("got %q", got)
	}
	if got := Shorten("abc", 6); got != "abc" {
		t.Errorf("got %q", got)
	}
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func TestMeterTerminal(t *testing.T) {
	var out bytes.Buffer
	c := &clock{t: time.Unix(1000, 0)}
	m := New(&out, true, "file.bin")
	m.now = c.now
	m.Update(0, 100<<20)
	c.t = c.t.Add(time.Second)
	m.Update(10<<20, 100<<20)
	c.t = c.t.Add(time.Second)
	m.Update(100<<20, 100<<20)
	got := out.String()
	for _, want := range []string{"file.bin", " 10%", "100%", "MiB/s", "ETA"} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%q", want, got)
		}
	}
	m.Finish()
	if !strings.HasSuffix(out.String(), "\r") {
		t.Error("Finish should clear the line")
	}
	n := out.Len()
	m.Finish()
	if out.Len() != n {
		t.Error("second Finish wrote more")
	}
}

func TestMeterRedrawIsThrottled(t *testing.T) {
	var out bytes.Buffer
	c := &clock{t: time.Unix(1000, 0)}
	m := New(&out, true, "x")
	m.now = c.now
	m.Update(1, 100)
	before := out.Len()
	c.t = c.t.Add(10 * time.Millisecond)
	m.Update(2, 100)
	if out.Len() != before {
		t.Error("redrew too soon")
	}
}

func TestMeterPlainOutputStepsOfTen(t *testing.T) {
	var out bytes.Buffer
	m := New(&out, false, "file.bin")
	m.Update(5, 100)
	m.Update(25, 100)
	m.Update(100, 100)
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "20%") || !strings.Contains(lines[1], "100%") {
		t.Fatalf("want a 20%% and a 100%% line, got:\n%s", out.String())
	}
	if strings.Contains(out.String(), "\r") {
		t.Error("plain output has carriage returns")
	}
}

func TestMeterEmptyFile(t *testing.T) {
	var out bytes.Buffer
	m := New(&out, false, "empty")
	m.Update(0, 0)
	if !strings.Contains(out.String(), "100%") {
		t.Errorf("got %q", out.String())
	}
}
