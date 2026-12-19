package instance

import (
	"fmt"
	"os"
	"strings"

	"github.com/loopthread/anvil/internal/core/fsutil"
)

// Property line kinds used by PropertiesDoc.
const (
	PropertyEntry   = "entry"
	PropertyComment = "comment"
	PropertyBlank   = "blank"
)

// PropertyLine is a single line of a Java .properties file. Comments and
// blank lines are kept verbatim so reading and writing a file does not lose
// them. Entry lines keep the raw text as well, so untouched lines round-trip
// byte for byte even when they use an unusual separator or spacing.
type PropertyLine struct {
	Kind  string `json:"kind"`
	Key   string `json:"key,omitempty"`
	Value string `json:"value,omitempty"`
	Raw   string `json:"raw,omitempty"`
}

// PropertiesDoc is an editable .properties document. Order, comments and
// duplicate keys are preserved.
type PropertiesDoc struct {
	Lines      []PropertyLine `json:"lines"`
	LineEnding string         `json:"lineEnding"`
}

// ParseProperties parses Java .properties data leniently. It never fails:
// lines it cannot make sense of are still kept as entries with whatever key
// and value could be split off, so saving cannot silently drop content.
func ParseProperties(data []byte) PropertiesDoc {
	doc := PropertiesDoc{LineEnding: "\n"}
	text := string(data)
	if strings.Contains(text, "\r\n") {
		doc.LineEnding = "\r\n"
	}
	if text == "" {
		return doc
	}
	lines := strings.Split(text, "\n")
	// A trailing newline produces one empty element; it is re-added on write.
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	for _, raw := range lines {
		raw = strings.TrimSuffix(raw, "\r")
		trimmed := strings.TrimLeft(raw, " \t\f")
		switch {
		case strings.TrimSpace(raw) == "":
			doc.Lines = append(doc.Lines, PropertyLine{Kind: PropertyBlank, Raw: raw})
		case strings.HasPrefix(trimmed, "#"), strings.HasPrefix(trimmed, "!"):
			doc.Lines = append(doc.Lines, PropertyLine{Kind: PropertyComment, Raw: raw})
		default:
			key, value := splitPropertyLine(raw)
			doc.Lines = append(doc.Lines, PropertyLine{Kind: PropertyEntry, Key: key, Value: value, Raw: raw})
		}
	}
	return doc
}

// splitPropertyLine splits a properties entry the way java.util.Properties
// does: the key ends at the first unescaped '=', ':' or whitespace, an
// optional single separator follows, and surrounding whitespace is skipped.
func splitPropertyLine(line string) (key, value string) {
	i := 0
	for i < len(line) {
		c := line[i]
		if c == '\\' {
			i += 2
			continue
		}
		if c == '=' || c == ':' || c == ' ' || c == '\t' || c == '\f' {
			break
		}
		i++
	}
	if i > len(line) {
		i = len(line)
	}
	key = line[:i]
	if i >= len(line) {
		return key, ""
	}
	j := i
	for j < len(line) && isPropertySpace(line[j]) {
		j++
	}
	if j < len(line) && (line[j] == '=' || line[j] == ':') {
		j++
		for j < len(line) && isPropertySpace(line[j]) {
			j++
		}
	}
	return key, line[j:]
}

func isPropertySpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\f'
}

// Bytes renders the document back to .properties text. Entry values with
// literal line breaks are escaped, since a properties file is line based.
func (d PropertiesDoc) Bytes() []byte {
	eol := d.LineEnding
	if eol != "\r\n" {
		eol = "\n"
	}
	var b strings.Builder
	for _, line := range d.Lines {
		b.WriteString(line.render())
		b.WriteString(eol)
	}
	return []byte(b.String())
}

func (l PropertyLine) render() string {
	if l.Kind != PropertyEntry {
		return l.Raw
	}
	if l.Raw != "" {
		key, value := splitPropertyLine(l.Raw)
		if key == l.Key && value == l.Value {
			return l.Raw
		}
	}
	return l.Key + "=" + escapePropertyValue(l.Value)
}

// escapePropertyValue renders a value so java.util.Properties reads back the
// same text: backslashes are escaped, line breaks become \n, and leading
// whitespace (which the parser would otherwise trim) is escaped.
func escapePropertyValue(value string) string {
	var b strings.Builder
	leading := true
	for i := 0; i < len(value); i++ {
		c := value[i]
		switch c {
		case 0:
			continue
		case '\\':
			b.WriteString(`\\`)
			leading = false
		case '\r':
			if i+1 < len(value) && value[i+1] == '\n' {
				i++
			}
			b.WriteString(`\n`)
			leading = false
		case '\n':
			b.WriteString(`\n`)
			leading = false
		case '\f':
			if leading {
				b.WriteString(`\f`)
			} else {
				b.WriteByte(c)
			}
			leading = false
		case ' ', '\t':
			if leading {
				if c == ' ' {
					b.WriteString(`\ `)
				} else {
					b.WriteString(`\t`)
				}
			} else {
				b.WriteByte(c)
			}
		default:
			b.WriteByte(c)
			leading = false
		}
	}
	return b.String()
}

// Get returns the effective value for key. Java gives the last duplicate
// precedence, so the last entry wins.
func (d PropertiesDoc) Get(key string) (string, bool) {
	value, found := "", false
	for _, line := range d.Lines {
		if line.Kind == PropertyEntry && line.Key == key {
			value, found = line.Value, true
		}
	}
	return value, found
}

// Set updates every entry with key, or appends one when key is absent.
func (d *PropertiesDoc) Set(key, value string) {
	found := false
	for i := range d.Lines {
		if d.Lines[i].Kind == PropertyEntry && d.Lines[i].Key == key {
			d.Lines[i].Value = value
			d.Lines[i].Raw = ""
			found = true
		}
	}
	if !found {
		d.Lines = append(d.Lines, PropertyLine{Kind: PropertyEntry, Key: key, Value: value})
	}
}

// Remove deletes every entry with key.
func (d *PropertiesDoc) Remove(key string) {
	lines := d.Lines[:0]
	for _, line := range d.Lines {
		if line.Kind == PropertyEntry && line.Key == key {
			continue
		}
		lines = append(lines, line)
	}
	d.Lines = lines
}

// Merge replaces managed keys in place and appends the ones that are missing.
func (d *PropertiesDoc) Merge(managed [][2]string) {
	want := make(map[string]string, len(managed))
	for _, kv := range managed {
		want[kv[0]] = kv[1]
	}
	seen := make(map[string]bool, len(managed))
	for i := range d.Lines {
		line := &d.Lines[i]
		if line.Kind != PropertyEntry {
			continue
		}
		value, ok := want[line.Key]
		if !ok {
			continue
		}
		line.Value = value
		line.Raw = ""
		seen[line.Key] = true
	}
	for _, kv := range managed {
		if !seen[kv[0]] {
			d.Lines = append(d.Lines, PropertyLine{Kind: PropertyEntry, Key: kv[0], Value: kv[1]})
		}
	}
}

// Validate checks that every entry can be written back as a properties line.
func (d PropertiesDoc) Validate() error {
	for i, line := range d.Lines {
		if line.Kind != PropertyEntry {
			continue
		}
		if err := validatePropertyKey(line.Key); err != nil {
			return fmt.Errorf("line %d: %w", i+1, err)
		}
		if strings.ContainsRune(line.Value, '\x00') {
			return fmt.Errorf("line %d: property %q contains a NUL byte", i+1, line.Key)
		}
	}
	return nil
}

func validatePropertyKey(key string) error {
	if key == "" {
		return fmt.Errorf("property key is empty")
	}
	if strings.ContainsAny(key, " \t\f\r\n=:\\") {
		return fmt.Errorf("property key %q cannot contain whitespace, '=', ':' or '\\\\'", key)
	}
	if strings.HasPrefix(key, "#") || strings.HasPrefix(key, "!") {
		return fmt.Errorf("property key %q cannot start with %q", key, key[:1])
	}
	return nil
}

// ManagedServerProperties returns the keys Anvil owns in server.properties,
// with the values stored in the instance record.
func ManagedServerProperties(in Instance) [][2]string {
	// A properties file is line based: a name with a line break would corrupt it.
	motd := strings.NewReplacer("\r", " ", "\n", " ").Replace(in.Name)
	return [][2]string{
		{"server-port", fmt.Sprint(in.Port)},
		{"rcon.port", fmt.Sprint(in.RCONPort)},
		{"rcon.password", in.RCONPassword},
		{"enable-rcon", fmt.Sprint(in.RCONEnabled)},
		{"motd", motd},
	}
}

// writeFileAtomic writes data to path through a temporary file in the same
// directory, so a crash cannot leave a half-written config behind.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	return fsutil.WriteFileAtomic(path, data, perm)
}
