package check

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/AlgoNode/tealgo/algopy/syntax"
)

// TestLimits gives the checker short sources that ask for much. Each must end
// soon, with an error that names the line, and what stands just below a limit
// must still be allowed.
func TestLimits(t *testing.T) {
	doubled := func(first, next string) string {
		text := "from algopy import *\n@subroutine\ndef f(a: UInt64) -> UInt64:\n    t0 = " + first + "\n"
		for i := 1; i <= 40; i++ {
			text += fmt.Sprintf("    t%d = "+next+"\n", i, i-1)
		}
		return text + "    return a\n"
	}
	records := func(base string) string {
		text := "import typing\nfrom algopy import *\nclass S0(" + base + "):\n    a: arc4.UInt64\n"
		for i := 1; i <= 40; i++ {
			text += fmt.Sprintf("class S%d(%s):\n    a: S%d\n    b: S%d\n", i, base, i-1, i-1)
		}
		return text + "@subroutine\ndef f(a: S40) -> None:\n    pass\n"
	}
	choice := "(1 if a else 2)"
	for range 5 {
		choice = "(" + choice + " + " + choice + ")"
	}
	tuple := func(expr string) string {
		return "from algopy import *\n@subroutine\ndef f(a: UInt64) -> UInt64:\n    return (" + expr + ")[0]\n"
	}
	for name, c := range map[string]struct{ text, want string }{
		"width":               {"A = 1\nX = f'{1:>99999999}'\n", "2:5: E_"},
		"width beyond an int": {"X = '%99999999999999999999d' % 1\n", "1:5: E_TYPE: the constant is too long"},
		"precision":           {"X = '%.9999999d' % 1\n", "1:5: E_TYPE: the constant is too long"},
		"places":              {"X = '" + strings.Repeat("{0:>1000000}", 2000) + "'.format(1)\n", "1:5: E_UNSUPPORTED: the constant is too long"},
		"f-string":            {"X = f'" + strings.Repeat("{1:>1000000}", 2000) + "'\n", "1:5: E_TYPE: the constant is too long"},
		"join":                {"A = 'a' * 1000000\nX = 'bb'.join([A, A])\n", "2:5: E_TYPE: the constant is too long"},
		"repeat":              {"X = 'ab' * 600000\n", "1:5: E_TYPE: the constant is too long"},
		"repeat often":        {"X = 'a' * 2 ** 80\n", "1:5: E_TYPE: the constant is too long"},
		"power":               {"X = 3 ** 3 ** 30\n", "1:5: E_TYPE: the constant is too long"},
		"shift":               {"X = 1 << 1 << 70\nY = 1 << X\n", "2:5: E_TYPE: the constant is too long"},
		"squares":             {"X = 2 ** 4000000 + 1\nY = X * X\nZ = Y * Y\n", "3:5: E_TYPE: the constant is too long"},
		"many lines": {func() string {
			var text strings.Builder
			for i := range 40 {
				fmt.Fprintf(&text, "X%d = 'a' * 1000000\n", i)
			}
			return text.String()
		}(), "17:"},
		"digits":        {"X = f'{10 ** 4300}'\n", "1:5: E_UNSUPPORTED"},
		"choices":       {"from algopy import *\n@subroutine\ndef f(a: UInt64) -> UInt64:\n    return a + " + choice + "\n", "4:"},
		"tuple":         {tuple("(a,) * 5000"), "4:13: E_TYPE: a tuple cannot be repeated that often"},
		"tuple often":   {tuple("(((a,) * 200) * 200) * 200"), "4:15: E_TYPE: a tuple cannot be repeated that often"},
		"tuple by 2^80": {tuple("(a,) * 2 ** 80"), "4:13: E_TYPE: a tuple cannot be repeated that often"},
		"tuples added":  {doubled("(a,)", "t%[2]d + t%[2]d"), "16:11: E_TYPE: the type is too large"},
		"tuples inside": {doubled("(a,)", "(t%[2]d, t%[2]d)"), "16:11: E_TYPE: the type is too large"},
		"structs":       {records("arc4.Struct"), "E_TYPE: the type is too large"},
		"named tuples":  {records("typing.NamedTuple"), "E_TYPE: the type is too large"},
		"below": {"A = 'a' * 1048576\nB = 1 << 8388607\nC = f'{10 ** 4299}'\nD = 5 >> 2 ** 90\nE = 0 << 2 ** 90\nF = 1 ** 2 ** 90\nG = '%1000d' % 1\n" +
			"from algopy import *\n@subroutine\ndef f(a: UInt64) -> UInt64:\n    return ((a,) * 4000)[0]\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			start := time.Now()
			f, err := syntax.Parse("a.py", []byte(c.text))
			if err != nil {
				t.Fatal(err)
			}
			got := ""
			if _, err := Module(f); err != nil {
				got = err.Error()
			}
			if c.want == "" && got != "" || !strings.Contains(got, c.want) {
				t.Errorf("got %.300q, want %q", got, c.want)
			}
			if len(got) > 20000 {
				t.Errorf("the message has %d bytes", len(got))
			}
			if took := time.Since(start); took > 20*time.Second {
				t.Errorf("took %v", took)
			}
			if runtime.ReadMemStats(&after); after.TotalAlloc-before.TotalAlloc > 400<<20 {
				t.Errorf("used %d MiB", (after.TotalAlloc-before.TotalAlloc)>>20)
			}
		})
	}
}

// TestDecode has the texts that the decoders of Go read and Python does not.
func TestDecode(t *testing.T) {
	for text, ok := range map[string]bool{"from_base32 ME======": true, "from_base32 ME": false, "from_base32 ME=====": false, "from_base32 MFRA": false, "from_base32 M=======": false,
		"from_base32 MEMEMEME========": false, "from_base32 ME======\n": false, "from_base32 MF\nRA====": false, "from_base32 MFRGGZDF": true, "from_base64 YQ==": true,
		"from_base64 YQ=\n=": false, "from_base64 YQ==\r\n": false, "from_base64 YQ": false, "from_hex 6a": true, "from_hex 6": false, "from_hex 6a\n": false} {
		name, value, _ := strings.Cut(text, " ")
		if _, err := Decode(name, value); (err == nil) != ok {
			t.Errorf("%q: %v", text, err)
		}
	}
	for text, want := range map[string]string{
		"A = 1\nX = '\\ud800'\n":       "2:5: E_TYPE: a str with half of a surrogate pair",
		"X = '%d and %d' % 5\n":        "1:5: E_TYPE: the format needs one place for one value",
		"X = '{0}{}'.format('a')\n":    "1:5: E_UNSUPPORTED: a format cannot count",
		"X = '{:>5}'.format(b'a')\n":   "1:5: E_UNSUPPORTED: this format is not supported",
		"X = 'a'.encode(5)\n":          "1:5: E_",
		"X = f'{2 ** 53 - 1:%}'\n":     "1:5: E_UNSUPPORTED",
		"X = '%s' % '\\u088f' == '%r'": "",
		"X = '%r' % '\\u088f'\n":       "1:5: E_TYPE: this format is not supported",
	} {
		if got := refusal(t, text); want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%q: got %s, want %s", text, got, want)
		}
	}
}
