package avm

import "fmt"

// Lengths tells which lengths of an operand an instruction accepts. With any
// other one it fails, whatever the bytes are.
type Lengths struct {
	Least, Most uint64
	Step        uint64 // they are multiples of it
}

// Has reports whether n is one of them.
func (l Lengths) Has(n uint64) bool { return l.Least <= n && n <= l.Most && n%max(l.Step, 1) == 0 }

func (l Lengths) String() string {
	switch {
	case l.Least == l.Most:
		return fmt.Sprint(l.Least, " bytes")
	case l.Step > 1:
		return fmt.Sprintf("a multiple of %d bytes", l.Step)
	}
	return fmt.Sprintf("at most %d bytes", l.Most)
}

func exact(n uint64) Lengths { return Lengths{n, n, 1} }
func many(n uint64) Lengths  { return Lengths{n, MaxValue, n} }

// byField has the operands whose lengths depend on the field, by position. The
// table of the instructions has the others in their types, such as [32]byte.
var byField = func() map[string]map[string]map[int]Lengths {
	hashed := map[int]Lengths{0: many(32)}
	// The node reads the numbers of an ECDSA check as numbers of any length, and
	// for the recovery of a key it only looks at both parts of the signature.
	number, part := Lengths{0, MaxValue, 1}, Lengths{0, 64, 1}
	numbers := map[int]Lengths{1: number, 2: number, 3: number, 4: number}
	all := map[string]map[string]map[int]Lengths{
		"falcon_verify": {"FalconDet1024": {2: exact(1793)}, "FalconDet512": {2: exact(897)}},
		"mldsa_verify": {
			"MLDSA44": {1: exact(2420), 2: exact(1312), 3: {0, 255, 1}},
			"MLDSA65": {1: exact(3309), 2: exact(1952), 3: {0, 255, 1}},
		},
		"ecdsa_verify":     {"Secp256k1": numbers, "Secp256r1": numbers},
		"ecdsa_pk_recover": {"Secp256k1": {2: part, 3: part}},
		"mimc":             {"BN254Mp110": hashed, "BLS12_381Mp111": hashed},
		"poseidon2":        {"BN254t2": hashed, "BLS12_381t2": hashed},
		"ec_add":           {}, "ec_scalar_mul": {}, "ec_multi_scalar_mul": {}, "ec_pairing_check": {}, "ec_subgroup_check": {}, "ec_map_to": {},
	}
	for _, c := range []struct {
		name string
		size uint64 // of a coordinate in g1
	}{{"BN254", 32}, {"BLS12_381", 48}} {
		for group, point := range map[string]uint64{c.name + "g1": 2 * c.size, c.name + "g2": 4 * c.size} {
			all["ec_add"][group] = map[int]Lengths{0: exact(point), 1: exact(point)}
			all["ec_scalar_mul"][group] = map[int]Lengths{0: exact(point), 1: {0, 32, 1}}
			all["ec_multi_scalar_mul"][group] = map[int]Lengths{0: many(point), 1: many(32)}
			all["ec_pairing_check"][group] = map[int]Lengths{0: many(point), 1: many(6*c.size - point)}
			all["ec_subgroup_check"][group] = map[int]Lengths{0: exact(point)}
		}
		all["ec_map_to"][c.name+"g2"] = map[int]Lengths{0: exact(2 * c.size)} // a g1 group takes any length
	}
	return all
}()

// Lengths returns those of a key, signature, proof, digest, point, scalar or
// context. It knows none for other operands.
func (op *Op) Lengths(imm []string, i int) (l Lengths, ok bool) {
	if len(imm) > 0 {
		if l, ok = byField[op.Name][imm[0]][i]; ok {
			return l, true
		}
	}
	var n uint64
	if i < len(op.Operands) {
		if _, err := fmt.Sscanf(op.Operands[i], "[%d]byte", &n); err == nil {
			return exact(n), true
		}
	}
	return l, false
}
