package front

import "strings"

// Version is the one number of a release: of the compiler, of its other programs
// and of the plugin. Its last part counts the repairs of one language.
const Version = "0.9.0"

// Language is the version of TealGo that this compiler builds, the first two
// parts of Version. docs/TealGo.md, "What stays", says what the next one may
// change.
var Language = Version[:strings.LastIndexByte(Version, '.')]
