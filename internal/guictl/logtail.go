package guictl

import (
	"bufio"
	"io"
	"os"
	"sync"
	"time"
)

const ringBufferCapacity = 500

// ringBuffer is a fixed-capacity FIFO of log lines.
type ringBuffer struct {
	mu    sync.Mutex
	cap   int
	lines []string
}

func newRingBuffer(capacity int) *ringBuffer {
	if capacity <= 0 {
		capacity = ringBufferCapacity
	}
	return &ringBuffer{cap: capacity}
}

func (b *ringBuffer) push(line string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.lines) == b.cap {
		// drop the oldest line by shifting; with 500 lines this is fast enough
		// for a GUI log and avoids an extra allocation per push.
		copy(b.lines, b.lines[1:])
		b.lines[len(b.lines)-1] = line
		return
	}
	b.lines = append(b.lines, line)
}

func (b *ringBuffer) snapshot() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]string, len(b.lines))
	copy(out, b.lines)
	return out
}

// tailer reads new bytes appended to a log file and pushes them into the
// ring buffer line-by-line.
type tailer struct {
	path string
	buf  *ringBuffer
}

func newTailer(path string, buf *ringBuffer) *tailer {
	return &tailer{path: path, buf: buf}
}

// start is a real `tail -f` follow: it reads everything currently in the
// file, then polls the file size every 200ms and reads whatever is new.
// It exits when stop is closed. The poll-then-read pattern correctly
// handles appends on every platform (in particular, on macOS, reading
// past EOF before more data is written returns EOF — the spec's previous
// implementation bailed on that case, so the GUI never saw new lines).
func (t *tailer) start(stop <-chan struct{}) {
	go func() {
		var (
			file *os.File
			err  error
		)
		// Retry opening the file: when the worker has not created the log
		// yet, the OS may report ENOENT for the first few hundred ms.
		for {
			file, err = os.Open(t.path)
			if err == nil {
				break
			}
			select {
			case <-stop:
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
		defer file.Close()

		// Drain whatever already exists.
		t.readNew(file)

		ticker := time.NewTicker(200 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				t.readNew(file)
			}
		}
	}()
}

// readNew reads from the current file offset to EOF, pushing each line
// into the ring buffer. It returns when the file is at EOF.
func (t *tailer) readNew(file *os.File) {
	info, err := file.Stat()
	if err != nil {
		return
	}
	cur, err := file.Seek(0, io.SeekCurrent)
	if err != nil {
		return
	}
	if info.Size() <= cur {
		return
	}
	if _, err := file.Seek(cur, io.SeekStart); err != nil {
		return
	}
	reader := bufio.NewReader(file)
	for {
		line, err := reader.ReadString('\n')
		if len(line) > 0 {
			trimmed := line
			if trimmed[len(trimmed)-1] == '\n' {
				trimmed = trimmed[:len(trimmed)-1]
			}
			t.buf.push(trimmed)
		}
		if err != nil {
			// EOF or I/O error: stop. The poll loop in start will
			// call us again when more data is appended.
			return
		}
	}
}

// LogTail is a synchronous read-only view of the worker log. It is
// independent of the live ring buffer used during a running session.
type LogTail struct {
	path   string
	maxLen int
}

// NewLogTail reads up to maxLen lines from path. The default max is 100.
func NewLogTail(path string, maxLen int) *LogTail {
	if maxLen <= 0 {
		maxLen = 100
	}
	return &LogTail{path: path, maxLen: maxLen}
}

// Snapshot returns the most recent maxLen lines as a single string with
// trailing newlines between entries. Missing file returns an empty string.
func (t *LogTail) Snapshot() (string, error) {
	data, err := os.ReadFile(t.path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	lines := splitLines(string(data))
	if len(lines) > t.maxLen {
		lines = lines[len(lines)-t.maxLen:]
	}
	out := ""
	for _, line := range lines {
		out += line + "\n"
	}
	return out, nil
}

func splitLines(s string) []string {
	var lines []string
	current := ""
	for _, r := range s {
		if r == '\n' {
			lines = append(lines, current)
			current = ""
			continue
		}
		current += string(r)
	}
	if current != "" {
		lines = append(lines, current)
	}
	return lines
}
