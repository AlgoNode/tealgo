package client

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// The generators write many strings of an interface file into the source of the
// client as they are. The file can come from anybody, so a string that could be
// more than a name, a type or a comment there must not reach them.
var (
	safeName = regexp.MustCompile(`^[\p{L}\p{M}\p{N}_./: -]*$`)
	safeType = regexp.MustCompile(`^(?:[(),]|\[[0-9]*\]|u?int[0-9]+|u?fixed[0-9]+x[0-9]+|byte|bool|address|string|account|asset|application|txn|pay|keyreg|acfg|axfer|afrz|appl|void)*$`)
	safeText = strings.NewReplacer("*/", "* /") // the only end of a comment in TypeScript
	// Of both standards, with the calls that ARC-32 allows.
	actions = strings.Fields("NoOp OptIn CloseOut ClearState UpdateApplication DeleteApplication no_op opt_in close_out clear_state update_application delete_application CALL CREATE ALL NEVER")
)

// guard refuses an interface file with such a string and gives the text of the
// others, with descriptions that stay inside of their comments.
func guard(text []byte) ([]byte, error) {
	var file any
	if err := json.Unmarshal(text, &file); err != nil {
		return nil, err
	}
	changed := false
	var walk func(v any, member string) (any, error)
	walk = func(v any, member string) (any, error) {
		check := func(kind, text string, ok bool) error {
			if ok {
				return nil
			}
			return fmt.Errorf("the interface file has %.100q as %s, which would be code in a client", text, kind)
		}
		switch v := v.(type) {
		case string:
			switch member {
			case "desc", "descr":
				clean := safeText.Replace(v)
				changed = changed || clean != v
				return clean, nil
			case "type", "keyType", "valueType":
				return v, check("a type", v, safeType.MatchString(v) || safeName.MatchString(v)) // or the name of a struct
			case "create", "call", "call_config", "bare_call_config":
				return v, check("an action", v, slices.Contains(actions, v))
			case "name", "struct", "source", "elements":
				return v, check("a name", v, safeName.MatchString(v) || member == "elements" && safeType.MatchString(v))
			}
		case []any:
			for i := range v {
				var err error
				if v[i], err = walk(v[i], member); err != nil {
					return nil, err
				}
			}
		case map[string]any:
			for _, key := range slices.Sorted(maps.Keys(v)) {
				name, types := key, ""
				switch member {
				case "networks": // hashes in base64, which no client uses
					name = ""
				case "hints": // signatures
					name, types, _ = strings.Cut(key, "(")
				}
				if err := check("a name", key, safeName.MatchString(name) && safeType.MatchString(types)); err != nil {
					return nil, err
				}
				inside := key
				if member == "call_config" || member == "bare_call_config" {
					if err := check("an action", key, slices.Contains(actions, key)); err != nil {
						return nil, err
					}
					inside = member
				}
				var err error
				if v[key], err = walk(v[key], inside); err != nil {
					return nil, err
				}
			}
		}
		return v, nil
	}
	file, err := walk(file, "")
	if err != nil || !changed {
		return text, err
	}
	return json.Marshal(file)
}
