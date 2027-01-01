package lexmechanic

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// The JSON Schemas in schema/ are published for readers in other languages.
// They must accept what Check accepts in the examples, and reject the
// breakage a schema can express.
func compileSchemas(t *testing.T) (lexicon, enlistment *jsonschema.Schema) {
	t.Helper()
	c := jsonschema.NewCompiler()
	ids := map[string]string{}
	for _, name := range []string{"lexicon.schema.json", "enlistment.schema.json"} {
		data, err := os.ReadFile("schema/" + name)
		if err != nil {
			t.Fatal(err)
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		// Register each schema under its published $id, so references
		// between them resolve here instead of over the network.
		id, _ := doc.(map[string]any)["$id"].(string)
		if id == "" {
			t.Fatalf("%s has no $id", name)
		}
		if err := c.AddResource(id, doc); err != nil {
			t.Fatal(err)
		}
		ids[name] = id
	}
	var err error
	if lexicon, err = c.Compile(ids["lexicon.schema.json"]); err != nil {
		t.Fatal(err)
	}
	if enlistment, err = c.Compile(ids["enlistment.schema.json"]); err != nil {
		t.Fatal(err)
	}
	return lexicon, enlistment
}

func asInstance(t *testing.T, v any) any {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestSchemasAgreeWithCheck(t *testing.T) {
	lexiconSchema, enlistmentSchema := compileSchemas(t)
	l, e := loadLexicon(t), loadEnlistment(t)
	if err := lexiconSchema.Validate(asInstance(t, l)); err != nil {
		t.Fatalf("lexicon schema rejects the example: %v", err)
	}
	if err := enlistmentSchema.Validate(asInstance(t, e)); err != nil {
		t.Fatalf("enlistment schema rejects the example: %v", err)
	}
	for _, name := range []string{"reserved incantation", "lex as machine-spirit", "wrong format", "nested machine-spirit path"} {
		broken := clone(t, l)
		lexiconCases[name].breakIt(&broken)
		if lexiconSchema.Validate(asInstance(t, broken)) == nil {
			t.Errorf("lexicon schema accepts %s", name)
		}
	}
	for name, breakIt := range map[string]func(*Enlistment){
		"bad sha256":           func(e *Enlistment) { e.Binary.SHA256 = "XYZ" },
		"relative binary path": func(e *Enlistment) { e.Binary.Path = "relative/qc" },
		"wrong format":         func(e *Enlistment) { e.Format = 0 },
	} {
		broken := clone(t, e)
		breakIt(&broken)
		if enlistmentSchema.Validate(asInstance(t, broken)) == nil {
			t.Errorf("enlistment schema accepts %s", name)
		}
	}
}
