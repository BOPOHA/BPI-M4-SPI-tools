// SPDX-License-Identifier: GPL-2.0-or-later
package image

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLoaderMetadata(t *testing.T) {
	record := Record{Bytes: 600, SHA256: strings.Repeat("a", 64)}
	m := LoaderMetadata{Format: "bpi-m4-spi-loader-v1", RAMGiB: 1, DDR: record, FSBL: record, Loader: record}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := ParseLoaderMetadata(data, "1"); err != nil || got != m {
		t.Fatalf("valid metadata: %v, %v", got, err)
	}
	if _, err := ParseLoaderMetadata(data, "2"); err == nil {
		t.Fatal("accepted the wrong RAM size")
	}
	for _, extra := range []string{` {}`, ` null`, ` trailing`} {
		if _, err := ParseLoaderMetadata(append(data, []byte(extra)...), "1"); err == nil {
			t.Fatalf("accepted extra data: %q", extra)
		}
	}
	unknown := append([]byte(`{"unknown":true,`), data[1:]...)
	if _, err := ParseLoaderMetadata(unknown, "1"); err == nil {
		t.Fatal("accepted an unknown field")
	}
	for _, bad := range []Record{
		{Bytes: 520, SHA256: record.SHA256},
		{Bytes: 0xc0001, SHA256: record.SHA256},
		{Bytes: 600, SHA256: strings.Repeat("A", 64)},
		{Bytes: 600, SHA256: strings.Repeat("z", 64)},
		{Bytes: 600, SHA256: "a"},
	} {
		m.Loader = bad
		data, _ := json.Marshal(m)
		if _, err := ParseLoaderMetadata(data, "1"); err == nil {
			t.Fatalf("accepted invalid loader record: %v", bad)
		}
	}
}
