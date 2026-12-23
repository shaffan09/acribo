package tests

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"acribo/service/settings"
)

func TestModelSave(t *testing.T) {
	root := t.TempDir()
	db := settings.NewSettingsForTest(root, nil)
	general := db.General()

	t.Log("general: ", general)

	general.RootDir = root
	general.Language = "cn/zh"

	err := general.Save()
	if err != nil {
		t.Log(err)
		t.Fail()
	}

	db.Close()

	data, err := os.ReadFile(filepath.Join(root, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}

	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}

	var persisted settings.GeneralSettings
	if err := json.Unmarshal(doc["general"], &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.Language != "cn/zh" {
		t.Fatalf("Language = %q, want %q", persisted.Language, "cn/zh")
	}

	reloaded := settings.NewSettingsForTest(root, nil)
	if got := reloaded.General().Language; got != "cn/zh" {
		t.Fatalf("reloaded Language = %q, want %q", got, "cn/zh")
	}

}

func TestModelGetDefault(t *testing.T) {
	db := settings.NewSettingsForTest(t.TempDir(), nil)
	general := db.General()
	typst := db.Typst()

	t.Log("general: ", general)
	t.Log("typst: ", typst)
	t.Log("editor: ", db.Editor())

	t.Cleanup(func() {
		db.Close()
	})

}

func TestGrammarSettings(t *testing.T) {
	root := t.TempDir()
	grammar := settings.NewSettingsForTest(root, nil).Grammar()
	if grammar.Enabled != "true" || grammar.SpellCheck != "true" || grammar.Dialect != "American" {
		t.Fatalf("unexpected defaults: %+v", grammar)
	}

	grammar.Enabled = "false"
	grammar.SpellCheck = "false"
	grammar.Dialect = "British"
	if err := grammar.Save(); err != nil {
		t.Fatal(err)
	}

	reloaded := settings.NewSettingsForTest(root, nil).Grammar()
	if reloaded.Enabled != "false" || reloaded.SpellCheck != "false" || reloaded.Dialect != "British" {
		t.Fatalf("settings are not kept: %+v", reloaded)
	}

	grammar.Dialect = "Klingon"
	if err := grammar.Save(); err == nil {
		t.Fatal("expected an error for an unknown dialect")
	}
	grammar.Dialect = "British"
	grammar.HarperPath = filepath.Join(root, "missing")
	if err := grammar.Save(); err == nil {
		t.Fatal("expected an error for a missing executable")
	}
}
