package unicode

import (
	"strings"
	"testing"
)

func TestNFCMatchesCanonicalNormalizationWithoutStreamSafeSeparators(t *testing.T) {
	marks := strings.Repeat("\u0315", 31)
	for _, tt := range []struct{ input, want string }{
		{"cafe\u0301", "café"},
		{"e" + marks + "\u0301", "é" + marks},
		{"e" + marks + "\u034f\u0301", "e" + marks + "\u034f\u0301"},
		{"\u1100\u1161" + marks, "가" + marks},
	} {
		if got := NFC(tt.input); got != tt.want {
			t.Errorf("NFC(%q) = %q; want %q", tt.input, got, tt.want)
		}
	}
}
