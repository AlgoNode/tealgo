package compiler

import (
	"encoding/binary"
	"strings"
	"testing"
)

// A loop over bytes takes each of them once, as in Go, and those of the value
// that stood there before the first turn.
func TestRangeBytesAsInGo(t *testing.T) {
	call := runs(t, "const typed bytes = \"xyz\"\ntype Tag [3]byte\nfunc read(b bytes) bytes { Log(\"read\"); return b }\n", "b bytes", `sum, last := 0, 0
for i, k := range read(b) {
	if k == 'n' { continue }
	if k == 'q' { break }
	sum += uint64(k) * (i + 1)
	last = i
	b = b + "n"
}
Log(Itob(sum) + Itob(last) + Itob(len(b)))
for i := range typed { sum += i }
for range b { sum++ }
for i, _ := range b { sum += i }
for _, k := range typed { sum += uint64(k - 'x') }
for _, k := range (Tag{1, 2, 4}) { sum += uint64(k) }
for i, k := range b[1:] { b = Itob(i) + Encode(k) }
Log(Itob(sum) + b)`, "run(byte[])void")
	model := func(b []byte) (logs []string, ok bool) {
		defer func() { ok = recover() == nil }()
		word := func(n int) string { return bigEndian(uint64(n)) }
		read := func(b []byte) []byte { logs = append(logs, "read"); return b }
		sum, last := 0, 0
		for i, k := range read(b) {
			if k == 'n' {
				continue
			}
			if k == 'q' {
				break
			}
			sum += int(k) * (i + 1)
			last = i
			b = append(b[:len(b):len(b)], 'n')
		}
		logs = append(logs, word(sum)+word(last)+word(len(b)))
		for i := range []byte("xyz") {
			sum += i
		}
		for range b {
			sum++
		}
		for i := range b {
			sum += i
		}
		for _, k := range []byte("xyz") {
			sum += int(k - 'x')
		}
		for _, k := range [3]byte{1, 2, 4} {
			sum += int(k)
		}
		for i, k := range b[1:] {
			b = append([]byte(word(i)), k)
		}
		logs = append(logs, word(sum)+string(b))
		return logs, true
	}
	for _, s := range []string{"", "a", "q", "n", "aq", "abn", "\x00\xff\x80", "one line", "quite", strings.Repeat("ab\x00", 20)} {
		want, ok := model([]byte(s))
		if !ok {
			want = nil
		}
		logs, fine := call(string(binary.BigEndian.AppendUint16(nil, uint16(len(s)))) + s)
		logged(t, s, want, logs, fine)
	}
}

// The loop over bytes is the one that counts them.
func TestRangeBytesPair(t *testing.T) {
	const top = "func copied(b bytes) bytes { return b }\n"
	comparePairs(t, []pair{
		{"index", top, "for i := range copied(Itob(x)) { y += i }", top, "for i := range len(copied(Itob(x))) { y += i }"},
		{"none", top, "for range copied(Itob(x)) { y++ }", top, "for range len(copied(Itob(x))) { y++ }"},
	})
}

func TestRejectRangeBytes(t *testing.T) {
	const reason = ": its characters are not its bytes, write range bytes(x) for the bytes"
	refusals(t, []struct{ at, body, reason string }{
		{"text", "for i := range text { x += i }", "E_TYPE: cannot range over string" + reason},
		{"\"abc\"", "for _, c := range \"abc\" { x += uint64(c) }", "E_TYPE: cannot range over a text" + reason},
		{"who", "for _, c := range who { x += uint64(c) }", "E_TYPE: cannot range over address"},
		{"c = ", "for _, c := range data { c = 1 }", "E_TYPE: loop binding c cannot be assigned"},
		{"+ c", "for _, c := range data { x = x + c }", "E_TYPE: operator + on uint64 and byte, convert the byte with uint64(...)"},
	}, func(body string) string { return strings.Replace(hinted, "%s", body, 1) })
}
