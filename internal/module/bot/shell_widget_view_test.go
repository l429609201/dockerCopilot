package bot

import (
	"bytes"
	"compress/zlib"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestWidgetPageSize(t *testing.T) {
	page := shellWidgetHTML()
	var buf bytes.Buffer
	w, err := zlib.NewWriterLevel(&buf, zlib.BestCompression)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Write([]byte(page)); err != nil {
		t.Fatal(err)
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	if len(page) == 0 || len(page) > 32768 || buf.Len() > 4096 {
		t.Fatalf("widget bytes: raw=%d compressed=%d", len(page), buf.Len())
	}
}
func TestWidgetFrameBudget(t *testing.T) {
	title := strings.Repeat("界", 100)
	for _, line := range []string{"<>&\"\\\n", "汉🙂", "a"} {
		output := strings.Repeat(line, 1000) + "末尾"
		raw := shellWidgetData("fixedNonce", title, output)
		var frame widgetFrame
		if len(raw) > 1024 || !utf8.ValidString(raw) {
			t.Fatalf("bad frame size %d", len(raw))
		}
		if err := json.Unmarshal([]byte(raw), &frame); err != nil {
			t.Fatal(err)
		}
		if frame.Token != "fixedNonce" || !strings.HasSuffix(output, frame.Output) || !strings.HasSuffix(frame.Output, "末尾") {
			t.Fatalf("not intact tail: %q", frame.Output)
		}
	}
}
