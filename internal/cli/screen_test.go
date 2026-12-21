package cli

import "testing"

func TestDisplayWidth(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]int{
		"api": 3, "diseño": 6, "disen\u0303o": 6, "設計": 4, "한글": 4, "🚀": 2, "": 0,
	} {
		if got := displayWidth(text); got != want {
			t.Errorf("displayWidth(%q) = %d, want %d", text, got, want)
		}
	}
}

func TestShorten(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		text  string
		width int
		want  string
	}{{"~/work", 10, "~/work"}, {"~/very/long/path", 10, "~/very/..."}, {"設計設計", 7, "設計..."}} {
		if got := shorten(tt.text, tt.width); got != tt.want {
			t.Errorf("shorten(%q, %d) = %q, want %q", tt.text, tt.width, got, tt.want)
		}
	}
}

func TestFormatSize(t *testing.T) {
	t.Parallel()
	for bytes, want := range map[int64]string{
		0: "0 B", 999: "999 B", 1000: "1 KB", 1234: "1.2 KB", 12_345_678: "12 MB",
		999_600: "1 MB", 3_000_000_000: "3 GB",
	} {
		if got := formatSize(bytes); got != want {
			t.Errorf("formatSize(%d) = %q, want %q", bytes, got, want)
		}
	}
}

func TestClean(t *testing.T) {
	t.Parallel()
	if got := clean("a\x1b[2J\n\u202eb\u009b"); got != "a?[2J??b?" {
		t.Errorf("clean = %q", got)
	}
}
