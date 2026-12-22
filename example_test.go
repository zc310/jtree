package jtree_test

import (
	"errors"
	"fmt"
	"strings"

	"github.com/zc310/jtree"
)

func ExampleDecodeLimit() {
	v, err := jtree.DecodeLimit(strings.NewReader(`{"id":42}`), 1024)
	if err != nil {
		panic(err)
	}
	fmt.Println(v.GetInt("id"))
	_, err = jtree.DecodeLimit(strings.NewReader("12"), 1)
	fmt.Println(errors.Is(err, jtree.ErrInputLimit))
	// Output:
	// 42
	// true
}

func Example() {
	obj := jtree.NewObject()
	if err := obj.Set("user.name", "Alice"); err != nil {
		panic(err)
	}
	if err := obj.Set("items[0].name", "book"); err != nil {
		panic(err)
	}

	value, found, err := obj.Get("user.name")
	if err != nil {
		panic(err)
	}
	if found {
		name, err := value.String()
		if err != nil {
			panic(err)
		}
		fmt.Println(name)
	}

	data, err := obj.MarshalJSON()
	if err != nil {
		panic(err)
	}
	fmt.Println(string(data))
	// Output:
	// Alice
	// {"items":[{"name":"book"}],"user":{"name":"Alice"}}
}

func ExampleSet() {
	// For multiple edits, parse once and reuse the *Value.
	text, err := jtree.Set(`{}`, "items[0].id", 1)
	if err != nil {
		panic(err)
	}
	fmt.Println(text)
	// Output: {"items":[{"id":1}]}
}

func ExampleValue_GetPointer() {
	obj, err := jtree.Parse(`{"users":[{"a/b":"Alice"}]}`)
	if err != nil {
		panic(err)
	}
	node, found, err := obj.GetPointer("/users/0/a~1b")
	if err != nil {
		panic(err)
	}
	if found {
		name, err := node.String()
		if err != nil {
			panic(err)
		}
		fmt.Println(name)
	}
	// Output: Alice
}

func ExampleValue_Walk() {
	obj, err := jtree.Parse(`{"metadata":{"x":null},"items":[null,{"a.b":null}]}`)
	if err != nil {
		panic(err)
	}
	err = obj.Walk(func(path string, node *jtree.Value) error {
		if path == "metadata" {
			return jtree.SkipChildren
		}
		if node.IsNull() {
			fmt.Println(path)
		}
		return nil
	})
	if err != nil {
		panic(err)
	}
	// Output:
	// items[0]
	// items[1]["a.b"]
}

func ExampleCompilePath() {
	last, err := jtree.CompilePath("items[-1]")
	if err != nil {
		panic(err)
	}
	items := jtree.MustCompilePath("items")
	obj := jtree.NewObject()
	for _, n := range []int{1, 2} {
		if err := items.Append(obj, n); err != nil {
			panic(err)
		}
		if err := last.Set(obj, n*10); err != nil {
			panic(err)
		}
	}
	data, err := obj.MarshalJSON()
	if err != nil {
		panic(err)
	}
	fmt.Println(string(data))
	// Output: {"items":[10,20]}
}

func ExampleGetMany() {
	data := []byte(`{"user":{"name":"Alice","tags":[1,2]}}`)
	raw, err := jtree.GetMany(data, "user.name", "user.tags[-1]", "user.age")
	if err != nil {
		panic(err)
	}
	fmt.Println(string(raw[0]), string(raw[1]), raw[2] == nil)
	// Output: "Alice" 2 true
}

func ExampleCompilePaths() {
	fields, err := jtree.CompilePaths("user.id", "items[-1]")
	if err != nil {
		panic(err)
	}
	var raw [][]byte
	for _, row := range []string{
		`{"user":{"id":1},"items":[10,20]}`,
		`{"user":{"id":2},"items":[30]}`,
	} {
		raw, err = fields.GetManyInto(raw, []byte(row))
		if err != nil {
			panic(err)
		}
		fmt.Println(string(raw[0]), string(raw[1]))
	}
	// Output:
	// 1 20
	// 2 30
}

func ExampleDecodeArray() {
	input := strings.NewReader(`[{"id":10},{"id":20}]`)
	var parser jtree.Parser
	err := parser.DecodeArray(input, func(i int, item *jtree.Value) error {
		fmt.Println(i, item.GetInt("id"))
		return nil
	})
	if err != nil {
		panic(err)
	}
	// Output:
	// 0 10
	// 1 20
}

func ExampleDecodeEach() {
	input := strings.NewReader("{\"id\":10}\n{\"id\":20}\n")
	var rows []*jtree.Value
	err := jtree.DecodeEach(input, func(_ int, row *jtree.Value) error {
		rows = append(rows, row)
		return nil
	})
	if err != nil {
		panic(err)
	}
	fmt.Println(rows[0].GetInt("id"), rows[1].GetInt("id"))
	// Output: 10 20
}

func ExampleDiff() {
	before := `{"items":[1],"old":true}`
	after := `{"items":[1,2],"old":false}`
	changes, err := jtree.Diff(before, after)
	if err != nil {
		panic(err)
	}
	for _, change := range changes {
		fmt.Println(change.Operation(), change.Path())
	}
	text, err := jtree.Edit(before, changes...)
	if err != nil {
		panic(err)
	}
	fmt.Println(text)
	// Output:
	// append items
	// set old
	// {"items":[1,2],"old":false}
}

func ExampleEdit() {
	text, err := jtree.Edit(`{"items":[1],"secret":true}`,
		jtree.WithAppend("items", 2, 3),
		jtree.WithSet("items[-1]", 4),
		jtree.WithDelete("secret"),
	)
	if err != nil {
		panic(err)
	}
	fmt.Println(text)
	// Output: {"items":[1,2,4]}
}

func ExampleCompact() {
	text, err := jtree.Compact(`{ "z": 1.20, "a": "x  y" }`)
	if err != nil {
		panic(err)
	}
	fmt.Println(text)
	// Output: {"z":1.20,"a":"x  y"}
}

func ExamplePretty() {
	text, err := jtree.Pretty(`{"id":42,"active":true}`)
	if err != nil {
		panic(err)
	}
	fmt.Println(text)
	// Output:
	// {
	//   "id": 42,
	//   "active": true
	// }
}

func ExampleRename() {
	text, err := jtree.Rename(`{"users":[{"id":1}]}`, "users[-1].id", "user_id")
	if err != nil {
		panic(err)
	}
	fmt.Println(text)
	// Output: {"users":[{"user_id":1}]}
}

func ExampleInsert() {
	text, err := jtree.Insert(`{"items":[1,4]}`, "items[-1]", 2, 3)
	if err != nil {
		panic(err)
	}
	fmt.Println(text)
	// Output: {"items":[1,2,3,4]}
}

func ExampleAppend() {
	text, err := jtree.Append(`{}`, "items", "pen", "book")
	if err != nil {
		panic(err)
	}
	fmt.Println(text)
	// Output: {"items":["pen","book"]}
}

func ExampleDeleteBytes() {
	data, err := jtree.DeleteBytes([]byte(`[1, 2, 3]`), "[1]")
	if err != nil {
		panic(err)
	}
	fmt.Println(string(data))
	// Output: [1,3]
}

func ExampleCreateMergePatch() {
	before := `{"name":"Alice","email":"a@example.com"}`
	after := `{"name":"Bob"}`
	patch, err := jtree.CreateMergePatch(before, after)
	if err != nil {
		panic(err)
	}
	result, err := jtree.MergePatch(before, patch)
	if err != nil {
		panic(err)
	}
	fmt.Println(patch)
	fmt.Println(result)
	// Output:
	// {"email":null,"name":"Bob"}
	// {"name":"Bob"}
}

func ExampleCreatePatch() {
	before := `{"items":[1,3]}`
	after := `{"items":[1,2,3],"note":null}`
	patch, err := jtree.CreatePatch(before, after)
	if err != nil {
		panic(err)
	}
	result, err := jtree.ApplyPatch(before, patch)
	if err != nil {
		panic(err)
	}
	fmt.Println(patch)
	fmt.Println(result)
	// Output:
	// [{"op":"add","path":"/items/1","value":2},{"op":"add","path":"/note","value":null}]
	// {"items":[1,2,3],"note":null}
}

func ExampleCompilePatch() {
	patch, err := jtree.CompilePatch(`[
		{"op":"test","path":"/version","value":1},
		{"op":"replace","path":"/version","value":2}
	]`)
	if err != nil {
		panic(err)
	}
	for _, doc := range []string{`{"id":10,"version":1}`, `{"id":20,"version":1}`} {
		out, err := patch.Apply(doc)
		if err != nil {
			panic(err)
		}
		fmt.Println(out)
	}
	// Output:
	// {"id":10,"version":2}
	// {"id":20,"version":2}
}

func ExampleApplyPatch() {
	result, err := jtree.ApplyPatch(`{"version":1,"tags":["go"]}`, `[
		{"op":"test","path":"/version","value":1},
		{"op":"add","path":"/tags/-","value":"json"},
		{"op":"replace","path":"/version","value":2}
	]`)
	if err != nil {
		panic(err)
	}
	fmt.Println(result)
	// Output: {"tags":["go","json"],"version":2}
}

func ExampleMergePatch() {
	text, err := jtree.MergePatch(
		`{"user":{"name":"Alice","email":"a@example.com"},"tags":["old"]}`,
		`{"user":{"email":null},"tags":["new"]}`,
	)
	if err != nil {
		panic(err)
	}
	fmt.Println(text)
	// Output: {"tags":["new"],"user":{"name":"Alice"}}
}

func ExampleValue_Merge() {
	obj, err := jtree.Parse(`{"user":{"name":"Alice","age":18},"tags":["old"]}`)
	if err != nil {
		panic(err)
	}
	if err := obj.Merge(map[string]any{
		"user": map[string]any{"age": 20},
		"tags": []string{"new"},
	}); err != nil {
		panic(err)
	}
	data, err := obj.MarshalJSON()
	if err != nil {
		panic(err)
	}
	fmt.Println(string(data))
	// Output:
	// {"tags":["new"],"user":{"age":20,"name":"Alice"}}
}
