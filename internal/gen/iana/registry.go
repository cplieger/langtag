// Package iana reads the IANA Language Subtag Registry's record format, the
// one file both the parser's tables and the English names of the subtags
// its aliases resolve to are generated from.
package iana

import (
	"errors"
	"fmt"
	"strings"
)

// Record is one registry record, each field keyed by name because a field
// such as Description repeats.
type Record map[string][]string

// One returns field's first value, "" when the record has none.
func (r Record) One(field string) string {
	if v := r[field]; len(v) > 0 {
		return v[0]
	}
	return ""
}

// ParseRecords reads the registry's record-jar format (RFC 5646 §3.1.1):
// records split on "%%" lines, "Field: value" lines, and continuation lines
// starting with a space. The first record holds only File-Date.
func ParseRecords(b []byte) (fileDate string, recs []Record, err error) {
	cur := Record{}
	var last string
	flush := func() {
		if len(cur) > 0 {
			recs = append(recs, cur)
		}
		cur, last = Record{}, ""
	}
	for n, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSuffix(line, "\r")
		switch {
		case line == "%%":
			flush()
		case line == "":
		case line[0] == ' ' || line[0] == '\t':
			vals := cur[last]
			if len(vals) == 0 {
				return "", nil, fmt.Errorf("registry line %d continues no field", n+1)
			}
			vals[len(vals)-1] += " " + strings.TrimSpace(line)
		default:
			name, value, found := strings.Cut(line, ":")
			if !found {
				return "", nil, fmt.Errorf("registry line %d has no field name: %q", n+1, line)
			}
			last = name
			cur[name] = append(cur[name], strings.TrimSpace(value))
		}
	}
	flush()
	if len(recs) == 0 || recs[0].One("File-Date") == "" {
		return "", nil, errors.New("registry has no File-Date record")
	}
	return recs[0].One("File-Date"), recs[1:], nil
}
