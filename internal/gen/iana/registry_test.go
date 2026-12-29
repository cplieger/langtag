package iana

import (
	"maps"
	"strings"
	"testing"
)

func records(t *testing.T, body string) []Record {
	t.Helper()
	_, recs, err := ParseRecords([]byte("File-Date: 2026-11-18\n%%\n" + body))
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

func TestSignLanguages(t *testing.T) {
	t.Parallel()
	recs := records(t, `Type: redundant
Tag: sgn-US
Preferred-Value: ase
%%
Type: redundant
Tag: SGN-gb
Preferred-Value: bfi
%%
Type: redundant
Tag: sgn-BE-FR
Preferred-Value: sfb
%%
Type: redundant
Tag: sgn-12
Preferred-Value: xxx
%%
Type: redundant
Tag: sgn-DE
%%
Type: redundant
Tag: sgn-JP
Preferred-Value: jsl
%%
Type: grandfathered
Tag: sgn-FR
Preferred-Value: fsl
%%
Type: redundant
Tag: zh-cmn
Preferred-Value: cmn
`)
	got, err := SignLanguages(recs)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"US": "ase", "GB": "bfi", "JP": "jsl"}; !maps.Equal(got, want) {
		t.Errorf("SignLanguages = %v, want %v: only a redundant sgn-XX record with an alphabetic region and a Preferred-Value", got, want)
	}
}

func TestSignLanguagesRefusesALanguageThatIsNotBare(t *testing.T) {
	t.Parallel()
	for _, pv := range []string{"sfs-ZA", "SFS", "s"} {
		recs := records(t, "Type: redundant\nTag: sgn-ZA\nPreferred-Value: "+pv+"\n")
		if _, err := SignLanguages(recs); err == nil || !strings.Contains(err.Error(), `"sgn-ZA" prefers`) {
			t.Errorf("SignLanguages over Preferred-Value %q = %v, want a refusal naming the tag", pv, err)
		}
	}
}

func TestParseRecordsNamesTheMalformedLine(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"File-Date: 2026-11-18\n%%\n  stray\n":               "registry line 3 continues no field",
		"File-Date: 2026-11-18\n%%\nType: language\nstray\n": `registry line 4 has no field name: "stray"`,
	} {
		if _, _, err := ParseRecords([]byte(in)); err == nil || err.Error() != want {
			t.Errorf("ParseRecords(%q) = %v, want %q", in, err, want)
		}
	}
}
