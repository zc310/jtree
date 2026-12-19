package jtree_test

import (
	"fmt"

	"github.com/zc310/jtree"
)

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
