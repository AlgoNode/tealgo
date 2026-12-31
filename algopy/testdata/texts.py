from algopy import ARC4Contract, Account, Bytes, String, UInt64, arc4, log, op


class Texts(ARC4Contract):
    @arc4.abimethod
    def index(self, b: Bytes, i: UInt64) -> Bytes:
        return b[i] + b[0] + b[-1] + b[-2]

    @arc4.abimethod
    def cut(self, b: Bytes, i: UInt64, j: UInt64) -> Bytes:
        return b[i:j] + b"|" + b[i:] + b"|" + b[:j] + b"|" + b[1:-1] + b"|" + b[-3:] + b"|" + b[:-300] + b"|" + b[2:300]

    @arc4.abimethod
    def bits(self, a: Bytes, b: Bytes) -> Bytes:
        c = (a & b) + (a | b) + (a ^ b"\x01\x02\x03")
        c ^= b"\xff"
        return ~c

    @arc4.abimethod
    def find(self, text: String, part: String) -> UInt64:
        n = UInt64(0)
        if part in text:
            n += 1
        if text.startswith(part):
            n += 2
        if text.endswith(part):
            n += 4
        if "a" in text:
            n += 8
        if part not in String("abcabd none"):
            n += 16
        if text.bytes[:2] in part.bytes:
            n += 32
        return n

    @arc4.abimethod
    def join(self, a: String, b: String) -> String:
        c = a + "-" + b
        c += "!"
        return String(", ").join((a, "x", b, c)) + String("").join((b, a)) + String("-").join(tuple("de"))

    @arc4.abimethod
    def equal(self, a: Bytes, b: Bytes, c: String) -> UInt64:
        return UInt64(1 if a == b else 2) + (4 if c != "none" else 8) + (16 if a else 32) + (64 if not c else 128)

    @arc4.abimethod
    def logs(self, a: UInt64, b: Bytes, c: String, d: bool) -> None:
        log(a, b, c, d, 5, "x", b"\x00", sep="/")
        log(a, d)
        log()
        log(b, sep=b"never")

    @arc4.abimethod
    def account(self, a: Account, raw: Bytes) -> Account:
        if not a:
            return Account(raw)
        if a == op.Global.zero_address or a != Account.from_bytes(raw):
            return a
        return Account("VCMJKWOY5P5P7SKMZFFOCEROPJCZOTIJMNIYNUCKH7LRO45JMJP6UYBIJA")

    @arc4.abimethod
    def decoded(self) -> Bytes:
        return Bytes.from_hex("DEADbeef") + Bytes.from_base32("MFRGG===") + Bytes.from_base64("YWJj")

    @arc4.abimethod
    def hashes(self, b: Bytes) -> Bytes:
        return op.sha256(b) + op.sha512_256(b)[:4] + op.itob(op.bitlen(b)) + op.bzero(3)
