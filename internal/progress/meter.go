package progress

import (
	"fmt"
	"io"
	"strings"
	"time"
)

const (
	barWidth       = 20
	labelWidth     = 28
	redrawEvery    = 100 * time.Millisecond
	speedSmoothing = 0.3
)

// Meter shows one transfer. On a terminal it redraws a single line; otherwise it prints a line at every
// 10 percent.
type Meter struct {
	out   io.Writer
	tty   bool
	label string
	now   func() time.Time

	lastTime time.Time
	lastDraw time.Time
	lastDone int64
	speed    float64
	drawn    int
	nextStep int
	finished bool
}

// New makes a meter that writes to out; label names the transfer.
func New(out io.Writer, tty bool, label string) *Meter {
	return &Meter{out: out, tty: tty, label: Shorten(Printable(label), labelWidth), now: time.Now, nextStep: 10}
}

// Update reports done of total bytes.
func (m *Meter) Update(done, total int64) {
	now := m.now()
	m.noteSpeed(now, done)
	if m.tty {
		if done < total && now.Sub(m.lastDraw) < redrawEvery {
			return
		}
		m.lastDraw = now
		m.draw(m.line(done, total))
		return
	}
	if pct := percent(done, total); pct >= m.nextStep {
		step := pct / 10 * 10
		fmt.Fprintf(m.out, "%s: %d%% (%s of %s)\n", m.label, step, Bytes(done), Bytes(total))
		m.nextStep = step + 10
	}
}

// Finish ends the transfer; on a terminal it clears the line so the next output starts clean.
func (m *Meter) Finish() {
	if m.finished {
		return
	}
	m.finished = true
	if m.tty && m.drawn > 0 {
		fmt.Fprintf(m.out, "\r%s\r", strings.Repeat(" ", m.drawn))
	}
}

// noteSpeed keeps a smoothed bytes-per-second value from the changes between updates.
func (m *Meter) noteSpeed(now time.Time, done int64) {
	if !m.lastTime.IsZero() {
		if dt := now.Sub(m.lastTime).Seconds(); dt > 0 {
			rate := float64(done-m.lastDone) / dt
			if m.speed == 0 {
				m.speed = rate
			} else {
				m.speed += speedSmoothing * (rate - m.speed)
			}
		}
	}
	m.lastTime, m.lastDone = now, done
}

func (m *Meter) line(done, total int64) string {
	pct := percent(done, total)
	filled := pct * barWidth / 100
	bar := strings.Repeat("#", filled) + strings.Repeat("-", barWidth-filled)
	text := fmt.Sprintf("%-*s %3d%% [%s] %s / %s", labelWidth, m.label, pct, bar, Bytes(done), Bytes(total))
	if m.speed > 0 {
		text += fmt.Sprintf("  %s/s", Bytes(int64(m.speed)))
		if done < total {
			text += "  ETA " + Duration(time.Duration(float64(total-done)/m.speed*float64(time.Second)))
		}
	}
	return text
}

// draw rewrites the current line, padding over a longer earlier one.
func (m *Meter) draw(text string) {
	pad := ""
	if m.drawn > len(text) {
		pad = strings.Repeat(" ", m.drawn-len(text))
	}
	fmt.Fprintf(m.out, "\r%s%s", text, pad)
	m.drawn = max(m.drawn, len(text))
}

func percent(done, total int64) int {
	if total <= 0 {
		return 100
	}
	return int(min(done, total) * 100 / total)
}
