package ir

// Fold computes a word operation on constants. It reports false for other
// operations and where the AVM would trap.
func Fold(op string, args []uint64) (uint64, bool) {
	is := func(on bool) (uint64, bool) {
		if on {
			return 1, true
		}
		return 0, true
	}
	switch len(args) {
	case 1:
		switch op {
		case "!":
			return is(args[0] == 0)
		case "~":
			return ^args[0], true
		}
	case 2:
		a, b := args[0], args[1]
		switch op {
		case "+":
			return a + b, a+b >= a
		case "-":
			return a - b, a >= b
		case "*":
			return a * b, a == 0 || a*b/a == b
		case "/":
			if b != 0 {
				return a / b, true
			}
		case "%":
			if b != 0 {
				return a % b, true
			}
		case "&":
			return a & b, true
		case "|":
			return a | b, true
		case "^":
			return a ^ b, true
		case "&&":
			return is(a != 0 && b != 0)
		case "||":
			return is(a != 0 || b != 0)
		case "==":
			return is(a == b)
		case "!=":
			return is(a != b)
		case "<":
			return is(a < b)
		case ">":
			return is(a > b)
		case "<=":
			return is(a <= b)
		case ">=":
			return is(a >= b)
		}
	case 3:
		if op == "select" {
			if args[2] != 0 {
				return args[1], true
			}
			return args[0], true
		}
	}
	return 0, false
}
