package applang

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// #2572: the API rejects languages it does not know, so this list and the
// catalogs under app/public/locales have to say the same thing. A catalog added
// without touching Codes would load fine in the browser and then get a 400 the
// moment somebody saved it as their preference, which is the confusing half of
// a half-added language.
func TestCodesMatchTheCatalogsOnDisk(t *testing.T) {
	root := filepath.Join("..", "..", "..", "app", "public", "locales")
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Skipf("sin el árbol de la app al lado (%v): este test solo corre en el repo completo", err)
	}
	var onDisk []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, e.Name(), "translation.json")); err != nil {
			t.Errorf("locales/%s existe pero no tiene translation.json", e.Name())
			continue
		}
		onDisk = append(onDisk, e.Name())
	}
	want := append([]string(nil), Codes...)
	sort.Strings(want)
	sort.Strings(onDisk)
	if len(want) != len(onDisk) {
		t.Fatalf("applang.Codes = %v, catálogos en disco = %v", want, onDisk)
	}
	for i := range want {
		if want[i] != onDisk[i] {
			t.Fatalf("applang.Codes = %v, catálogos en disco = %v", want, onDisk)
		}
	}
}

func TestValidChoice(t *testing.T) {
	for _, code := range Codes {
		if !Valid(code) {
			t.Errorf("Valid(%q) = false", code)
		}
	}
	if Valid(Auto) {
		t.Error(`Valid("auto") = true: "auto" no es un catálogo, solo una preferencia`)
	}
	if !ValidChoice(Auto) {
		t.Error(`ValidChoice("auto") = false`)
	}
	for _, bad := range []string{"", "EN", "en-US", "xx", "auto "} {
		if ValidChoice(bad) {
			t.Errorf("ValidChoice(%q) = true", bad)
		}
	}
}
