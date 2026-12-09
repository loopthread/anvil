package cli

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/loopthread/anvil/internal/core/events"
	"github.com/loopthread/anvil/internal/core/progress"
)

const (
	ansiClear = "\r\x1b[K"
	barWidth  = 24
)

// startProgressRenderer prints task progress to w until the returned stop
// function is called. Progress goes to stderr so command output stays clean.
func startProgressRenderer(w *os.File, bus *events.Bus) func() {
	if bus == nil {
		return func() {}
	}
	ch := bus.Subscribe(progress.Topic, 256)
	stop := make(chan struct{})
	done := make(chan struct{})
	go renderProgress(w, ch, stop, done)
	return func() {
		close(stop)
		<-done
		bus.Unsubscribe(progress.Topic, ch)
	}
}

type rateSample struct {
	at      time.Time
	current int64
	detail  string
	rate    float64
}

func renderProgress(w *os.File, ch <-chan events.Event, stop <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	tty := isTerminal(w)
	tasks := map[string]progress.Event{}
	samples := map[string]*rateSample{}
	var lastID, lastLine string
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	handle := func(ev events.Event) {
		p, ok := ev.Data.(progress.Event)
		if !ok {
			return
		}
		switch p.Phase {
		case progress.PhaseStart, progress.PhaseProgress:
			tasks[p.TaskID] = p
			lastID = p.TaskID
			updateSample(samples, p)
			if !tty && p.Phase == progress.PhaseStart {
				fmt.Fprintf(w, "→ %s\n", p.Title)
			}
		default:
			if tty {
				fmt.Fprint(w, ansiClear)
			}
			fmt.Fprintln(w, finalLine(p))
			lastLine = ""
			delete(tasks, p.TaskID)
			delete(samples, p.TaskID)
			lastID = latestTask(tasks)
		}
	}

	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return
			}
			handle(ev)
		case <-stop:
			// Drain whatever is already queued so final lines are printed
			// before the process exits.
			for {
				select {
				case ev, ok := <-ch:
					if !ok {
						return
					}
					handle(ev)
				default:
					if tty && lastLine != "" {
						fmt.Fprint(w, ansiClear)
					}
					return
				}
			}
		case <-ticker.C:
			if !tty {
				continue
			}
			p, ok := tasks[lastID]
			if !ok {
				if lastLine != "" {
					fmt.Fprint(w, ansiClear)
					lastLine = ""
				}
				continue
			}
			line := activeLine(p, samples[p.TaskID])
			if line != lastLine {
				fmt.Fprintf(w, "\r\x1b[K%s", line)
				lastLine = line
			}
		}
	}
}

func latestTask(tasks map[string]progress.Event) string {
	var best string
	var at int64
	for id, p := range tasks {
		if p.At >= at {
			best, at = id, p.At
		}
	}
	return best
}

func updateSample(samples map[string]*rateSample, p progress.Event) {
	s := samples[p.TaskID]
	if s == nil || s.detail != p.Detail || p.Current < s.current {
		samples[p.TaskID] = &rateSample{at: time.Now(), current: p.Current, detail: p.Detail}
		return
	}
	now := time.Now()
	dt := now.Sub(s.at).Seconds()
	if dt < 0.1 {
		return
	}
	inst := float64(p.Current-s.current) / dt
	if s.rate <= 0 {
		s.rate = inst
	} else {
		s.rate = 0.7*s.rate + 0.3*inst
	}
	s.at = now
	s.current = p.Current
}

func activeLine(p progress.Event, s *rateSample) string {
	name := p.Detail
	if name == "" {
		name = p.Title
	}
	if p.Steps > 0 {
		name = fmt.Sprintf("%s (%d/%d)", name, p.Step, p.Steps)
	}
	if len(name) > 48 {
		name = name[:47] + "…"
	}
	bar := renderBar(p)
	pct := ""
	if p.Total > 0 {
		pct = fmt.Sprintf(" %3.0f%%", float64(p.Current)/float64(p.Total)*100)
	}
	size := formatBytes(p.Current)
	if p.Total > 0 {
		size += " / " + formatBytes(p.Total)
	}
	extra := ""
	if s != nil && s.rate > 0 && p.Total > 0 {
		extra = " · " + formatBytes(int64(s.rate)) + "/s"
		if remain := float64(p.Total-p.Current) / s.rate; remain > 1 {
			extra += " · " + formatETA(remain)
		}
	}
	return fmt.Sprintf("%s%s %s%s · %s", bar, pct, size, extra, name)
}

func renderBar(p progress.Event) string {
	if p.Total <= 0 {
		// Indeterminate: a segment sliding across the bar.
		pos := int(time.Now().UnixMilli()/80) % (barWidth + 6)
		var b strings.Builder
		for i := 0; i < barWidth; i++ {
			if i >= pos-6 && i < pos {
				b.WriteString("█")
			} else {
				b.WriteString("░")
			}
		}
		return b.String()
	}
	filled := int(float64(p.Current) / float64(p.Total) * barWidth)
	if filled > barWidth {
		filled = barWidth
	}
	if filled < 0 {
		filled = 0
	}
	return strings.Repeat("█", filled) + strings.Repeat("░", barWidth-filled)
}

func finalLine(p progress.Event) string {
	switch p.Phase {
	case progress.PhaseDone:
		return "✓ " + p.Title
	case progress.PhaseCanceled:
		return "⊘ " + p.Title + " (cancelled)"
	default:
		if p.Error != "" {
			return "✗ " + p.Title + ": " + p.Error
		}
		return "✗ " + p.Title
	}
}

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

func formatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

func formatETA(seconds float64) string {
	d := time.Duration(seconds) * time.Second
	if d >= time.Minute {
		return fmt.Sprintf("ETA %dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("ETA %ds", int(d.Seconds()))
}
