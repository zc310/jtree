# jtree

[![Go Reference](https://img.shields.io/badge/GoDoc-reference-007d9c?style=for-the-badge&amp;logo=go)](https://pkg.go.dev/github.com/zc310/jtree) [![Coverage Status](https://img.shields.io/coverallsCoverage/github/zc310/jtree?branch=main&amp;style=for-the-badge)](https://coveralls.io/github/zc310/jtree?branch=main)

一个 Go 风格的动态 JSON 库，支持路径读写、数组操作和 JSON 标准库互操作。
当前模块要求 Go 1.18 或更高版本。JSON 解析由库内实现完成，语法和 Unicode
处理以 `encoding/json` 为兼容目标。

## 快速开始

```go
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"

	"github.com/zc310/jtree"
)

func main() {
	obj, err := jtree.Parse(`{"user":{"name":"Alice"}}`)
	if err != nil {
		log.Fatal(err)
	}

	if err := obj.Set("user.age", int64(18)); err != nil {
		log.Fatal(err)
	}
	if err := obj.Set("items[0].name", "book"); err != nil {
		log.Fatal(err)
	}

	value, found, err := obj.Get("user.name")
	if err != nil {
		log.Fatal(err)
	}
	if found {
		name, err := value.String()
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(name)
	}

	if err := json.NewEncoder(os.Stdout).Encode(obj); err != nil {
		log.Fatal(err)
	}
}
```

使用 `NewObject()` 或 `NewArray()` 可以创建空容器。`New(value)` 接受
`encoding/json` 能够编码的 Go 值，包括结构体、map、切片和标量。
`Value` 的零值表示 JSON null。

## 直接从 JSON 字节取值

```go
data := []byte(`{"items":[{"id":"42","name":"Tom","active":1}]}`)
name := jtree.GetString(data, "items", "0", "name") // "Tom"
id := jtree.GetInt(data, "items", "0", "id")       // 42
ok := jtree.GetBool(data, "items", "0", "active")  // true
raw := jtree.GetRaw(data, "items", "0", "name")    // []byte(`"Tom"`)
b := jtree.GetBytes(data, "items", "0", "name")     // []byte("Tom")
```

每个参数对应一层。对象按完整键名匹配（包括点和方括号），数组按十进制下标读取。不传键时读取根节点。重复键取第一次出现的值。快速取值假定输入为合法 JSON，命中即返回。非法输入可能使 `GetRaw` 返回无效片段、`Exists` 返回 true；需要校验时用 `ParseBytes`。

包级函数支持标量转换，树节点方法仍严格区分类型。`GetInt`、`GetInt64` 接受十进制整数及其字符串，`GetFloat` 接受有限浮点数及其字符串；布尔值转为 1 或 0。`GetBool` 支持布尔字符串和数字，非零为真。`GetString`、`GetBytes` 解码字符串，数字和布尔值保留原文。字段缺失、null 或转换失败时返回零值。

`Exists` 对 null 返回 true。`GetRaw` 返回原始 JSON 切片（包括 null），未找到时返回 nil。`GetBytes` 在无需解码时也共享输入内存；复用输入前请复制需要保留的字节。`GetString` 返回独立字符串。

### 批量读取

`GetMany(data, paths...)` 先校验完整 JSON，再按共享路径前缀读取多个值。
它使用下文的路径语法，支持负数索引。只读少量字段且已知输入合法时，
`GetRaw` 可以在命中后提前返回。

```go
data := []byte(`{"user":{"name":"Alice","tags":[1,2],"note":null}}`)
raw, err := jtree.GetMany(data, "user.name", "user.tags[-1]", "user.note", "user.age")
if err != nil {
    return err
}
fmt.Println(string(raw[0]), string(raw[1]), string(raw[2]), raw[3] == nil)
// "Alice" 2 null true
```

结果按路径顺序排列，每项都是输入的只读切片，包含原始 JSON（字符串保留引号）。
需要复用输入时，请先复制要保留的结果。重复键取第一次出现的值；路径缺失或
类型不匹配返回 `nil`。JSON 或路径语法错误时，整个调用返回 `nil` 和错误。

多份文档读取同一组字段时，可用 `CompilePaths` 预先解析路径并共享公共前缀：

```go
fields, err := jtree.CompilePaths("user.id", "user.name", "items[-1]")
if err != nil {
    return err
}
var raw [][]byte
for _, data := range documents {
    raw, err = fields.GetManyInto(raw, data)
    if err != nil {
        return err
    }
    fmt.Println(string(raw[0]), string(raw[1]), string(raw[2]))
}
```

`fields.GetMany(data)` 每次返回新的结果列表。`GetManyInto` 在容量足够时
覆盖旧列表，未命中和容量范围内未使用的位置都会清为 `nil`，即使传入 `raw[:0]`。
如需保护后面的其他数据，请用三下标切片限制容量。两者都校验完整输入，结果中的每个值
仍引用输入字节。多个协程可以共享 `PathSet`，各自使用独立的结果列表。

## XML 转 JSON

导入 `github.com/zc310/jtree/xml`。批量解析时可使用 `var p xml.Parser`，调用同名方法复用节点。
下次解析（即使失败）、`p.Reset()` 或 `p.Release()` 会使旧树失效，需保留时请先调用 `Clone()`。

`xml.Parse(text)`、`xml.ParseBytes(data)` 和 `xml.Decode(reader)`
直接生成 `*jtree.Value`。`xml.Decode` 逐个读取 XML 标记直到 EOF，结果树保存在内存中。
字节切片在解析返回后即可修改。三个入口均可传入一个可选的 `xml.Options`。

```go
v, err := xml.Parse(`<user id="001">
    <age>28</age>
    <skill>Go</skill>
    <skill>Java</skill>
</user>`, xml.Options{InferTypes: true})
if err != nil {
    log.Fatal(err)
}
fmt.Println(v.GetInt("user.age"), v.GetString("user.skill[1]")) // 28 Java
data, err := v.MarshalJSON()
if err != nil {
    log.Fatal(err)
}
fmt.Println(string(data)) // {"user":{"@id":"001","age":28,"skill":["Go","Java"]}}
```

- 默认保留根节点。`OmitRoot` 只返回根元素的值。属性名加 `@`，例如 `user.@id`。
- 默认文本和属性都是字符串，空元素为 `""`。`TrimSpace` 去除元素文本两端的空白。
  `InferTypes` 识别 JSON 数字以及 `true`、`false`，`001` 和 `null` 仍是字符串。
- 同名子元素按出现顺序组成数组。只有一个 `<skill>Go</skill>` 时，默认得到 `"skill":"Go"`。
  设置 `ForceArray: []string{"skill"}` 可得到 `"skill":["Go"]`，方便统一按数组读取。
  该选项按子元素名匹配所有层级，不创建缺失字段。
- 命名空间使用 `{URI}本地名`，例如 `["{urn:shop}item"]`，忽略命名空间声明。
- 有属性或子元素时，直接文本和 CDATA 合并到 `#text`；有子元素时忽略纯空白缩进。
  `<p>A<b>B</b>C</p>` 得到 `{"p":{"#text":"AC","b":"B"}}`。转换不保留文本与子元素
  的交错顺序、注释和处理指令，无法据此完整还原 XML。
- 使用标准库 `encoding/xml`，输入为 UTF-8，只接受一个根元素，最多嵌套 1024 层。
  拒绝 DTD 等指令，不加载外部实体。

## 路径

| 路径 | 含义 |
| --- | --- |
| `user.name` | 对象的嵌套字段 |
| `items[0].name` | 数组第一个元素的字段 |
| `items[-1].name` | 数组最后一个元素的字段 |
| `["a.b"]` | 名称为 `a.b` 的字段 |
| `items[0]["a[1]"]` | 字段名包含方括号 |
| `[""]` | 空字符串字段名 |
| 空字符串 | 当前值本身 |

未加引号的字段名可以包含有效 UTF-8 字符，`.`、`[`、`]` 除外。方括号中的
字段名使用 JSON 双引号字符串语法，因此可以写 `["quote\""]` 或
`["\u4f60\u597d"]`。数组索引允许前导零（`[01]` 等同于 `[1]`）。方括号内不支持额外空白、
单引号、正号、负零或通配符。

不含转义的字段名可以直接引用路径字符串。长期保存编译后的路径，或用路径
新增对象字段时，可能同时保留整条路径字符串。

路径中的负数索引从数组末尾计数：`[-1]` 是最后一个，`[-2]` 是倒数第二个。
例如 `jtree.Delete("[1,2,3]", "[-1]")` 返回 `[1,2]`。负数索引越界时，
`Get` 返回未找到，`Delete` 不删除任何元素，`Set` 返回 `ErrIndexOutOfRange`。
该语法仅用于路径，`At` 和快速字节取值函数的下标规则不变。

只需要结果时，可以用便捷方法或包级泛型函数：

```go
name := obj.GetString("user.name", "匿名")
age := obj.GetInt("user.age", 18)
id := obj.GetInt64("user.id")
unsignedID := obj.GetUint64("user.id") // 仅接受 uint64 范围内的无符号整数
created := obj.GetTime("created_at") // RFC 3339 字符串，可含小数秒
price := obj.GetFloat("items[0].price")
active := obj.GetBool("user.active", true)
ids := jtree.Get[[]int](obj, "ids")
users := jtree.Get[[]User](obj, "users")
for _, item := range obj.GetArray("items") {
    fmt.Println(item.GetString("name"))
}
```

路径无效、字段缺失、节点为 null、接收者为 nil 或转换失败时，返回第一个默认值，
未指定则返回类型零值。空路径读取当前节点。`GetArray` 返回 `[]*Value` 浅拷贝，
节点仍指向原树；读取失败返回 nil，空数组返回非 nil 的空切片。
泛型读取强类型数组时，任一元素转换失败则整个结果回退。结构体和 map 按
`encoding/json` 的规则解码。

`Get[uint64](obj, "id")` 和 `Get[[]uint64](obj, "ids")` 直接从整数文本读取，
保留完整的 64 位精度。数字字符串、小数、指数形式和超出目标类型范围的整数
都会触发默认值。`Get[[]byte]` 读取的是 0 到 255 的整数数组。

`Get[float32]` 和 `Get[[]float32]` 直接按 32 位浮点精度舍入，支持小数和
指数形式。超出范围时返回默认值；极小的数可能舍入为正零或负零。
切片中任一元素溢出时，整个切片回退到默认值。

需要保留 `-0`、`1.2500e+10` 等数字原文时，可用 `Get[json.Number]` 或
`Get[[]json.Number]`。这两个泛型接口也接受内容符合 JSON 数字语法的字符串，
例如 `"42"`，不接受 `" 42"` 或 `"01"`。只允许数字节点时请用 `v.Number()`。
从 `Parse` 得到的树读取时，数字文本可能引用整份输入；从 `Parser.ParseBytes`
或 `Parser.Decode` 的可复用缓冲区读取时会复制文本，返回值可跨解析调用保留。
读取 `[]string` 或 `[]json.Number` 时，需复制的短文本共享最多 4 KiB 的存储块，
超过 1 KiB 的单项独立复制。保留其中一项可能同时保留它所在的存储块。

需要区分失败原因时，`Get(path)` 返回 `(*Value, found, error)`：

- 字段不存在或数组下标超出范围：`found == false`，`error == nil`。
- 字段存在且值为 JSON null：`found == true`，可以用 `value.IsNull()` 判断。
- 路径格式错误或中途遇到不匹配的类型：返回错误。

`Set(path, value)` 会按后续路径创建缺失的对象或数组。对数组来说，索引可以
指向已有元素，或等于当前长度以追加元素；不允许跳过元素创建空洞。
已有的 null 或其他类型不匹配的中间节点不会被自动覆盖，操作返回错误。
设置空路径会替换当前值。`Set` 自身失败时不会修改树；传入值的自定义
`MarshalJSON` 若有副作用，则由其自身负责。

`node, err := obj.GetOrSet("name", "default")` 仅在路径缺失时按 `Set` 规则写入默认值。
已有的 null 也会保留。返回的节点属于原树。

`count, err := obj.Increment("count", 1)` 返回累加后的 `int64`。缺失时从零开始，
负增量可用于递减。已有值必须是 `int64` 范围内的整数，溢出或类型错误时保持原值。
并发修改同一棵树需要调用方加锁。

零值 `var v jtree.Value` 表示 JSON null，`v.Get("a")` 和 `v.Set("a", 1)`
都会返回 `ErrTypeMismatch`。可先用 `v.Set("", jtree.NewObject())` 初始化根对象。

`Delete(path)` 返回是否删除成功。删除数组元素会移动其后的元素；空路径
不能删除。如果要将当前值设为 null，可以使用 `Set("", nil)`。

`public, err := obj.Pick("id", "name")` 只保留指定的顶层键；
`safe, err := obj.Omit("password", "token")` 排除指定的顶层键。两者都按原始键名匹配，
忽略缺失的键，返回独立的深拷贝。`Pick()` 返回空对象，`Omit()` 复制完整对象。
非对象接收者会返回错误。

对于不想按路径解释的字段名，可以使用 `Lookup(key)` 精确读取，例如：
`obj.Lookup("a.b")`。`Keys()` 返回按字典序排列的对象键；数组可以使用
`Len()`、`At(index)` 和 `Append(value)`。

### 预编译路径

反复访问同一条路径时，可以用 `CompilePath` 解析一次，复用返回的 `Path`。
它支持 `Get`、`Set`、`Delete`、`Rename`、`Insert` 和 `Append`。负数索引按每次操作时的数组长度
计算。`Path` 的零值表示根路径。同一个 `Path` 可以跨协程共享；并发修改
同一棵树仍需自行同步。

```go
last, err := jtree.CompilePath("items[-1].name")
if err != nil {
    return err
}
value, found, err := last.Get(obj)
```

固定路径可用 `MustCompilePath` 初始化；语法错误会触发 panic，外部输入请用
`CompilePath`。`Path.Append` 会先转换全部参数，转换失败不会追加部分元素。

## JSON Pointer（RFC 6901）

`GetPointer` 接收普通字符串形式的 JSON Pointer，例如 `/users/0/name`。
空字符串表示根节点，`/` 表示空键。字段名中的 `~` 写成 `~0`，`/` 写成
`~1`，点和方括号无需转义。不接受以 `#` 开头的 URI 片段，也不做百分号解码。

```go
obj, err := jtree.Parse(`{"users":[{"a/b":"Alice"}]}`)
if err != nil {
    return err
}
name, found, err := obj.GetPointer("/users/0/a~1b")
```

对象中的 `0`、`01` 和 `-` 都是字面键名。数组只接受无前导零的非负十进制
下标，`-` 表示末尾之后不存在的元素。字段缺失、数组越界或数组中的 `-`
返回 `(nil, false, nil)`；JSON `null` 仍算命中。非法语法返回 `ErrInvalidPath`，
继续访问标量的子节点返回 `ErrTypeMismatch`，可用 `errors.Is` 判断。

重复查询可用 `CompilePointer` 或 `MustCompilePointer`，再调用 `pointer.Get(obj)`。
数组下标格式在实际遇到数组时才校验。`Path.JSONPointer()` 可将已编译的
普通路径转换为指针，例如 `users[0].name` 转为 `/users/0/name`。负数下标依赖
具体数组长度，无法直接转换。指针在每一层按实际节点类型解释，转换后应在
相同结构的文档上使用。

## 遍历 JSON

`(*Value).Walk` 按深度优先顺序访问根节点和所有子节点，先访问父节点。
根路径是空字符串；对象字段按键名字典序访问，数组按下标递增访问。
回调收到的路径可以保留，之后可用同一棵树的 `Get` 读取对应节点。

```go
err := obj.Walk(func(path string, node *jtree.Value) error {
    if path == "metadata" {
        return jtree.SkipChildren
    }
    if node.IsNull() {
        fmt.Println(path)
    }
    return nil
})
```

返回 `jtree.SkipChildren` 跳过当前节点的所有子节点，返回 `jtree.StopWalk`
提前结束并让 `Walk` 返回 `nil`。其他错误原样返回。遍历期间请勿修改树或
复用解析器。需要批量修改时，可以先收集路径，再在遍历结束后操作。

## 校验与格式化 JSON

`jtree.Valid(text)` 和 `jtree.ValidBytes(data)` 判断输入是否恰好包含一个完整的
JSON 值，允许首尾空白。它们使用 `encoding/json` 的语法校验，不构建树。
解析和一次性修改已经包含校验，无需提前调用。

`Compact` 去除字符串以外的多余空白，`Pretty` 默认使用两个空格缩进。
可传入一个仅含空格或制表符的缩进字符串；传入 `""` 时只换行、不缩进。
两者都校验完整输入，保留字段顺序、重复键、数字写法和字符串转义，末尾不加换行。

```go
small, err := jtree.Compact(`{ "z": 1.20, "a": [1, 2] }`)
if err != nil {
    return err
}
text, err := jtree.Pretty(small, "\t")
```

`CompactBytes` 和 `PrettyBytes` 不修改输入，返回独立的切片。出错时字符串
版本返回 `""`，字节版本返回 `nil`，同时返回错误。

## 一次性修改 JSON

只改一处时，可以直接使用包级函数。每次调用都会校验完整的 JSON，按上述
`*Value` 的路径规则修改并返回紧凑 JSON。常见操作直接定位并替换字节区间，
遇到缺失的中间节点或目标键重复等情况时，会回退到树操作。连续修改多处时，建议用
`Parse` 或 `ParseBytes` 解析一次，在同一个 `*Value` 上操作，最后再序列化。

```go
text, err := jtree.Set(`{}`, "items[0].id", 1) // {"items":[{"id":1}]}
if err != nil {
    return err
}
data, err := jtree.DeleteBytes([]byte(`[1, 2, 3]`), "[1]") // [1,3]
if err != nil {
    return err
}
fmt.Println(text, string(data))
```

`Set` 和 `SetBytes` 用空路径替换根值。普通字符串即使包含 JSON 也会写成
字符串；要写入其中的 JSON 值，可传入 `json.RawMessage`。
`Delete` 和 `DeleteBytes` 不允许空路径。路径不存在时仍成功返回紧凑 JSON；
需要判断是否实际删除时，请用 `(*Value).Delete`。

`Rename` 和 `RenameBytes` 只修改同一个对象内的字段名。源路径必须以对象键
结尾；新名称按完整的 UTF-8 字符串处理，可以为空，也可以包含点或方括号。

```go
text, err := jtree.Rename(`{"user":{"id":1}}`, "user.id", "user.id")
// {"user":{"user.id":1}}
```

源字段不存在或名称相同时不做修改。若目标字段已存在（包括值为 `null`），
返回 `ErrKeyExists`。`obj.Rename(path, newKey)` 和 `Path.Rename` 还会报告
是否实际改名，原来的子节点引用仍然有效。批量修改使用 `WithRename`。

`Append` 和 `AppendBytes` 可以向指定数组一次追加多个值，空路径表示根数组。
缺失的数组按 `Set` 的规则创建；已有的目标必须是数组，`null` 也会返回类型错误。
不传追加值时，已有数组保持不变，缺失的数组仍会创建。

```go
text, err := jtree.Append(`{"items":[1]}`, "items", 2, 3) // {"items":[1,2,3]}
```

`Insert` 和 `InsertBytes` 的路径必须以数组下标结尾。新值依次插入该位置，
原元素和后续元素向右移动。`[-1]` 表示在最后一个元素之前插入；下标等于
数组长度时追加，不能跳过元素。缺失的数组可以通过 `[0]` 创建。
不传值时仍会校验位置，缺失的数组仍会创建。

```go
text, err := jtree.Insert(`{"items":[1,4]}`, "items[-1]", 2, 3) // {"items":[1,2,3,4]}
```

树操作使用 `obj.Insert("items[1]", 2, 3)`，批量修改使用 `jtree.WithInsert("items[1]", 2, 3)`。

输出不保证保留原始空白、字段顺序或转义形式。字节版本不会修改输入，返回的
切片与输入相互独立。出错时，函数返回错误，字符串结果为 `""`，字节结果为 `nil`。

## 批量修改

`Edit` 和 `EditBytes` 只解析、序列化各一次，按顺序执行修改。数组下标会按
每一步执行时的内容重新计算。可以将修改保存为 `[]jtree.Change` 后重复使用。

```go
text, err := jtree.Edit(`{"items":[1],"secret":true}`,
    jtree.WithAppend("items", 2, 3),
    jtree.WithSet("items[-1]", 4),
    jtree.WithDelete("secret"),
)
// {"items":[1,2,4]}
```

未提供修改时返回重新序列化的紧凑 JSON。任一步失败即停止，错误包含从 1 开始的
操作序号和路径，支持 `errors.Is`。失败时 `Edit` 返回空字符串，`EditBytes`
返回 `nil`，不返回中间结果。自定义 `MarshalJSON` 的外部副作用无法撤销。

### 连续修改多份文档

`Parser.EditBytesInto` 复用解析器缓存和输出切片。每次调用从切片开头写入，
空间不足时自动扩容，请使用返回的切片。

```go
var p jtree.Parser
var dst []byte
changes := []jtree.Change{jtree.WithSet("active", true), jtree.WithDelete("secret")}
for _, data := range documents {
    out, err := p.EditBytesInto(dst, data, changes...)
    if err != nil {
        return err
    }
    dst = out
    fmt.Println(string(out))
}
```

输入先复制到解析器中，因此可以传入 `p.EditBytesInto(data, data, changes...)`
覆盖原缓冲区。结果独立于解析器，复用同一输出缓冲区前若需保留结果，请先复制。
失败返回 `nil`。解析或修改失败时尚未写入输出；序列化失败时缓冲区可能已部分改写。
该方法遵循 `p.SetMaxDepth` 的输入深度限制，并使上一次解析的树失效。
自定义 `MarshalJSON` 回调中不要复用同一个解析器。

对多份文档执行相同的修改时，可以在循环外预编译路径：

```go
plan, err := jtree.CompileChanges(changes...)
if err != nil {
    return err
}
for _, data := range documents {
    dst, err = p.EditCompiledBytesInto(dst, data, plan)
    if err != nil {
        return err
    }
    fmt.Println(string(dst))
}
```

也可以直接调用 `plan.Edit(text)` 或 `plan.EditBytes(data)`。编译时检查操作和路径语法，
执行时按顺序转换值、解析负下标。修改值不会被深拷贝，并发共享 `ChangeSet` 时需确保
这些值可安全并发读取，每个协程使用独立的解析器和输出缓冲区。

## 比较 JSON

`Diff(before, after)` 返回按顺序执行的 `[]jtree.Change`，可交给 `Edit` 或
`EditBytes`。`DiffBytes` 接收两个字节切片；已有两棵树时，使用
`before.Diff(after)`。修改列表可以重复使用，之后修改树或复用输入缓冲区
不会影响结果。

```go
before := `{"items":[1],"old":true}`
after := `{"items":[1,2],"old":false}`
changes, err := jtree.Diff(before, after)
if err != nil {
    return err
}
for _, change := range changes {
    fmt.Println(change.Operation(), change.Path())
}
// append items
// set old
text, err := jtree.Edit(before, changes...)
```

连续比较多份文档时，`Parser.DiffBytesInto` 可以复用解析器和修改列表：

```go
var p jtree.Parser
var changes []jtree.Change
for i := 1; i < len(versions); i++ {
    next, err := p.DiffBytesInto(changes, versions[i-1], versions[i])
    if err != nil {
        return err
    }
    changes = next
    fmt.Println(len(changes))
}
```

直接传入上次返回的切片，无需截成 `[:0]`，这样结果变短时也能清除旧元素的引用。
输入解析失败时返回 `nil` 和错误，不改写原列表。两个输入分别受 `SetMaxDepth` 限制。
修改列表可在解析器或输入缓冲区复用后继续使用，包括传给同一解析器的 `EditBytesInto`。
若要在复用列表前保存结果，可用 `saved := append([]jtree.Change(nil), changes...)`。

没有差异时 `len(changes) == 0`。比较忽略空白、对象字段顺序和等价的字符串
转义，保留数字写法的差异（例如 `1` 和 `1.0`）。缺失字段和 `null` 有区别。
数组长度变化时，先保留相同的前缀和后缀，再按下标比较中间的元素。
例如 `[1,4,5]` 变成 `[1,2,3,4,5]` 时，`Diff` 生成一条 `insert`，在 `[1]`
处插入 `2,3`。连续追加也会合并为一次操作；删除按下标从大到小执行。
重复值使插入位置有多种选择时，优先保留前缀。不保证操作数最少。

修改列表使用本库的路径语法，不能直接作为 RFC 6902 JSON Patch 发送。
应用时应使用生成差异时的源文档；`Edit` 不检查旧值是否匹配。

## JSON Patch（RFC 6902）

`ApplyPatch` 和 `ApplyPatchBytes` 接收目标文档和 JSON 操作数组，适用于
`application/json-patch+json`。路径使用 JSON Pointer，操作依次执行。

```go
result, err := jtree.ApplyPatch(`{"version":1,"tags":["go"]}`, `[
    {"op":"test","path":"/version","value":1},
    {"op":"add","path":"/tags/-","value":"json"},
    {"op":"replace","path":"/version","value":2}
]`)
// {"tags":["go","json"],"version":2}
```

- `add` 写入对象字段或插入数组元素，`/-` 可向数组末尾追加。父节点必须存在。
- `remove` 和 `replace` 要求目标存在。空路径可替换根值；本库不支持删除整个文档。
- `move` 从 `from` 移除原值，再按移除后的下标插入；`copy` 创建独立副本。
  单次调用中 `copy` 累计复制的紧凑 JSON 上限为 16 MiB，超过时返回 `ErrPatchLimit`。
- `test` 按 JSON 值比较，忽略对象字段顺序，数字按数值精确比较，`1` 和 `1.0`
  相等。值不相等或路径不存在时返回 `ErrPatchTest`。

操作失败时错误包含从 1 开始的序号，可用 `errors.Is` 检查错误类型。
字符串和字节版本分别返回 `""` 或 `nil`。`obj.ApplyPatch(patch)` 接收 JSON
字符串，先在副本上执行，全部成功后替换原树；成功后请重新获取子节点引用。
需要将字段设为 `null` 时，可用 `add` 或 `replace` 显式写入 `null`。

### 重复应用同一份补丁

多份文档使用相同补丁时，`CompilePatch` 或 `CompilePatchBytes` 可以一次解析
操作、JSON Pointer 和补丁值。编译时检查操作格式和指针语法；路径是否存在、
数组下标是否合法、`test` 是否通过等检查在每次应用时执行。

```go
patch, err := jtree.CompilePatch(`[
    {"op":"test","path":"/version","value":1},
    {"op":"replace","path":"/version","value":2}
]`)
if err != nil {
    return err
}
for _, data := range documents {
    out, err := patch.ApplyBytes(data)
    if err != nil {
        return err
    }
    fmt.Println(string(out))
}
```

`patch.Apply(text)` 返回字符串，`patch.ApplyBytes(data)` 返回独立的字节切片。
`patch.ApplyTo(obj)` 全部成功后才替换原树，成功后需要重新获取子节点引用。
`Patch` 零值等价于 `[]`。多个协程可以共享编译结果，各自操作独立的文档；
每次调用单独计算 `copy` 额度。`CompilePatch` 的结果和应用补丁后的树可能
引用补丁字符串。`CompilePatchBytes` 会复制输入，返回后可以复用输入缓冲区。

连续处理多份文档时，`Parser.ApplyPatchBytesInto` 还可以复用解析器和输出缓冲区：

```go
var p jtree.Parser
var dst []byte
for _, data := range documents {
    out, err := p.ApplyPatchBytesInto(dst, data, patch)
    if err != nil {
        return err
    }
    dst = out
    fmt.Println(string(out))
}
```

输出从 `dst` 开头写入，容量不足时自动扩容。输入先复制到解析器中，因此可用
`p.ApplyPatchBytesInto(data, data, patch)` 覆盖输入。结果独立于解析器，若要跨
输出缓冲区复用保留结果，请先复制。解析或补丁操作失败时返回 `nil`，不改写
目标缓冲区；序列化失败时缓冲区可能已部分改写。

此方法会使解析器上次返回的树失效。`SetMaxDepth` 限制输入文档的深度，
补丁结果仍遵循 JSON Patch 的 10000 层上限。并发处理时可共享 `patch`，
每个协程应使用独立的解析器和输出缓冲区。

### 生成 JSON Patch

`CreatePatch(before, after)` 生成可交给 `ApplyPatch` 的 RFC 6902 操作数组。
字节版本是 `CreatePatchBytes`。已有树时，`before.CreatePatch(after)` 返回
可直接传给 `obj.ApplyPatch` 的补丁字符串。

```go
before := `{"items":[1,3]}`
after := `{"items":[1,2,3],"note":null}`
patch, err := jtree.CreatePatch(before, after)
if err != nil {
    return err
}
// [{"op":"add","path":"/items/1","value":2},{"op":"add","path":"/note","value":null}]
result, err := jtree.ApplyPatch(before, patch)
```

比较时忽略对象字段顺序、空白和等价的字符串转义，保留数字写法的变化。
相同文档生成 `[]`。生成器只使用 `add`、`remove` 和 `replace`，数组长度
变化时会跳过相同的前缀和后缀，每个新增元素对应一条 `add`。操作数不保证最少。若补丁的外层数组和操作对象
使嵌套深度超过 10000 层，生成会返回错误。

| 需求 | 生成 | 应用 |
| --- | --- | --- |
| 在 Go 中查看和复用 `[]Change` | `Diff` | `Edit` |
| 传输标准操作数组，含数组插入或写入 `null` | `CreatePatch` | `ApplyPatch` |
| 传输以对象为主的增量更新，`null` 表示删除 | `CreateMergePatch` | `MergePatch` |

### 批量生成补丁

多次比较字节切片时，可复用一个 `Parser` 和输出缓冲区。以下示例生成 RFC 6902
补丁；需要 RFC 7396 时，将方法换成 `p.CreateMergePatchBytesInto`。

```go
var p jtree.Parser
var dst []byte
for i := 1; i < len(versions); i++ {
    out, err := p.CreatePatchBytesInto(dst, versions[i-1], versions[i])
    if err != nil {
        return err
    }
    dst = out
    fmt.Println(string(out))
}
```

两个输入都会完整解析，分别受 `SetMaxDepth` 限制。输出从 `dst` 开头写入，
容量不足时自动扩容。`dst` 可以与任一输入重叠，但会覆盖相应数据。返回结果
独立于解析器，复用输出缓冲区前请复制需要保留的补丁。失败返回 `nil`，
编码失败时缓冲区可能已部分改写。每次调用都会使解析器上次返回的树失效。

## 合并

`Merge(value)` 将传入值合并到当前 `Value`。双方都是对象时，按字段递归合并；
其他情况直接用传入值替换原值，包括数组、标量和 null。null 是普通值，不会删除字段。
传入的 `*Value`、`Value` 或其他可转换为 JSON 的 Go 值会被复制。

```go
base, err := jtree.Parse(`{"user":{"name":"Alice","age":18},"tags":["old"]}`)
if err != nil {
    return err
}
if err := base.Merge(map[string]any{
    "user": map[string]any{"age": 20},
    "tags": []string{"new"},
}); err != nil {
    return err
}
// 结果：{"tags":["new"],"user":{"age":20,"name":"Alice"}}
```

传入值无法转换为 JSON 或包含循环引用时，`Merge` 返回错误且不会修改当前值。
自定义 `MarshalJSON` 的副作用由其自身负责。对来自 `Get`、`Lookup` 或 `At`
的节点调用 `Merge` 也会更新原树。

### JSON Merge Patch（RFC 7396）

`MergePatch` 和 `MergePatchBytes` 接收完整的目标 JSON 和补丁 JSON，返回紧凑
JSON。补丁对象中的 `null` 删除对应字段，缺失字段直接忽略。键名按字面量匹配，
对象递归处理，数组整体替换。根补丁为 `null` 时，整个结果为 `null`。

```go
text, err := jtree.MergePatch(
    `{"name":"Alice","email":"a@example.com","tags":["old"]}`,
    `{"email":null,"tags":["new"]}`,
)
// {"name":"Alice","tags":["new"]}
```

已有树时，`obj.MergePatch(value)` 接收 Go 值。要传入编码好的 JSON 补丁，
请使用 `json.RawMessage`；普通 Go 字符串会作为字符串替换当前节点。
需要将字段值设为 `null` 并保留字段时，使用 `Merge` 或 `Set`。

批量处理时，`Parser.MergePatchBytesInto` 复用解析器缓存和输出切片：

```go
var p jtree.Parser
var dst []byte
patch := []byte(`{"email":null,"active":true}`)
for _, data := range documents {
    out, err := p.MergePatchBytesInto(dst, data, patch)
    if err != nil {
        return err
    }
    dst = out
    fmt.Println(string(out))
}
```

每次调用都会完整解析两个输入，分别检查 `SetMaxDepth` 限制，并使解析器上次
返回的树失效。解析失败时返回 `nil`，不改写 `dst`。输出从 `dst` 开头写入，
容量不足时自动扩容。`dst` 可以与目标或补丁重叠；若要重复使用同一份补丁，
请避免覆盖它。结果独立于解析器，复用输出缓冲区前请复制需要保留的结果。

### 生成 Merge Patch

`CreateMergePatch(before, after)` 生成可用于 HTTP PATCH 的 JSON 文档，
媒体类型为 `application/merge-patch+json`。字节版本是 `CreateMergePatchBytes`，
已有树时使用 `before.CreateMergePatch(after)`，得到独立的 `*Value` 补丁。

```go
before := `{"name":"Alice","email":"a@example.com"}`
after := `{"name":"Bob"}`
patch, err := jtree.CreateMergePatch(before, after)
if err != nil {
    return err
}
// patch: {"email":null,"name":"Bob"}
result, err := jtree.MergePatch(before, patch)
```

相同对象的补丁为 `{}`。数组或标量作为根值时，即使未变化也返回目标值本身，
因为对它们应用 `{}` 会把根值改为空对象。数组内的 `null` 会随整个数组保留。

RFC 7396 用 `null` 表示删除字段，无法新增值为 `null` 的对象字段，也无法将已有
非空字段改为 `null`。此时错误包含字段路径，可用 `errors.Is(err, jtree.ErrUnrepresentablePatch)`
判断。原来就为 `null` 的字段可以保持不变。需要在本库中表达任意字段变化时，
可使用 `Diff` 和 `Edit`。

## 数字和类型

JSON 数字以 `json.Number` 保存，解析时不会先转成 `float64`。`Number()`
返回数字文本。`Int64()` 在转换失败或溢出时返回错误，只接受整数字面量，
例如 `1`；`1.0` 和 `1e0` 需要使用其他方式处理。`Float64()` 遵循 Go 的
浮点转换规则，结果可能舍入，过小的数可能变成零，溢出时返回错误。
`String()`、`Bool()` 等访问方法要求对应的 JSON 类型，不会隐式转换。

`GetInt` 的范围取决于目标平台的 `int` 宽度。跨平台读取可能超过 32 位的
整数时，请使用 `GetInt64` 或 `Int64()`。路径中的数组下标也必须能用 `int`
表示，超出范围时返回 `ErrInvalidPath`。

可以使用 `errors.Is` 判断 `ErrInvalidPath`、`ErrTypeMismatch`、
`ErrIndexOutOfRange` 等错误。路径不存在由 `found` 表示。

## JSON 和数据所有权

- `Parse`、`ParseBytes` 和 `Decode(io.Reader)` 各读取一个完整 JSON 值，
  尾部只允许空白；语法和 Unicode 处理以 Go 的 `encoding/json` 为兼容目标，
  错误文本不保证逐字一致。
- `Parse(text)` 的结果可能直接引用输入字符串中的字段名、字符串值和数字文本，
  不会复制它们。`ParseBytes(data)` 一次性复制完整输入，调用方之后可以重用或修改
  `data`。长期持有某个字段的字符串或数字文本可能让整份输入副本留在内存中。
  `Decode` 读取到 EOF 后直接解析内存中的完整文档。
- `buf, err = v.MarshalTo(buf[:0])` 复用输出缓冲区。传入 `buf` 会在原有内容后
  追加紧凑 JSON，不加换行。请使用返回的切片，扩容时底层数组可能改变。
  出错时返回原切片，原长度以外的空间可能已被写入。
- `Value` 和 `*Value` 实现了 `json.Marshaler`，`*Value` 实现了
  `json.Unmarshaler`。`Encode(io.Writer)`
  写出一个 JSON 值和一个换行符，也可以使用 `json.MarshalIndent` 格式化。
- 当 `encoding/json` 把 JSON null 解码到 `*Value` 类型的字段时，它会将该指针
  设为 nil；如果需要始终保留一个可调用的 null 节点，可使用 `Value` 值字段。
- `Get`、`Lookup`、`At` 返回原树中的节点，通过它们修改会影响原树。如果节点
  被删除或替换，之前取得的节点不会再连接到原位置。
- `New`、`Set`、`Append`、`Merge` 会复制传入的数据，`Clone()` 返回独立的深拷贝。
  `Interface()` 返回独立的 Go 数据，其中 JSON 数字仍是 `json.Number`。
- 请通过 `*Value` 传递，不要按值复制 `Value`。并发修改，或者同时读取和修改
  同一棵树时，需要由调用方同步。

## 限制单份 JSON 的输入大小

`DecodeLimit(reader, maxBytes)` 和 `p.DecodeLimit(reader, maxBytes)` 接受 `int64`
字节上限，包含前后空白。以下示例限制为 1 MiB：

```go
v, err := jtree.DecodeLimit(reader, 1<<20)
if errors.Is(err, jtree.ErrInputLimit) {
    return fmt.Errorf("JSON 超过 1 MiB: %w", err)
}
if err != nil {
    return err
}
process(v)
```

上限不能为负。恰好达到上限时仍需确认 EOF；超限时最多多读一个字节，
返回 `nil` 和可用 `errors.Is` 判断的 `ErrInputLimit`。例如输入 `12`、上限
为 1 时会报超限，避免误把 `1` 当作完整文档。超限后不会读完剩余输入。

限制只针对输入字节数，解析后的节点和缓冲区可能占用更多内存。
`p.DecodeLimit` 与 `p.Decode` 一样会使上次解析结果失效，即使本次读取失败。

## 限制 JSON 嵌套深度

`Parser.SetMaxDepth` 可以和输入字节上限一起使用：

```go
var p jtree.Parser
if err := p.SetMaxDepth(64); err != nil {
    return err
}
v, err := p.DecodeLimit(reader, 1<<20)
if errors.Is(err, jtree.ErrDepthLimit) {
    return fmt.Errorf("JSON 嵌套超过 64 层: %w", err)
}
if err != nil {
    return err
}
process(v)
```

每个对象或数组计一层，标量不增加深度。例如 `{"a":[0]}` 深度为 2。
可设置 1～10000，传 0 恢复默认上限 10000。非法设置返回错误并保留原配置。
`p.Reset()` 保留此设置，`p.Release()` 恢复默认值。该设置只影响此解析器
后续的 JSON 读取，不影响包级函数。

`p.DecodeArray` 的外层数组计一层，`p.DecodeEach` 对每个值单独计数。
流式读取先由标准库识别完整元素，再检查自定义深度；过深的元素不会传入回调，
已完成的回调不会回滚。深度限制不能替代输入大小限制。

## 流式读取

`DecodeArray` 从 `io.Reader` 逐项读取一个顶层数组，结束后只允许空白。
`DecodeEach` 按 `encoding/json.Decoder` 的规则连续读取 JSON 值，适用于
JSON Lines 和多行 JSON。它不强制每行一个值；空输入或全空白输入会成功结束。
两者都只需缓冲当前值及预读数据，单个值仍需完整放入内存。

```go
var parser jtree.Parser
err := parser.DecodeArray(reader, func(index int, item *jtree.Value) error {
    fmt.Println(index, item.GetInt("id"))
    return nil
})
```

回调按输入顺序执行，下标从 0 开始。返回错误会立即停止并原样返回该错误。
解码器可能预读后续数据，停止后不能依赖底层 reader 的位置。后续输入有误时，
先前回调的操作不会回滚。

包级 `jtree.DecodeArray` 和 `jtree.DecodeEach` 为每个值创建独立的树，可直接
保存节点。`Parser` 方法会复用存储，需要保留的节点请在回调内调用 `Clone()`。
回调期间不要用同一个 `Parser` 解析其他数据。`Parser` 直接借用解码器的当前元素缓冲区，
回调结束后节点立即失效。解码器仍需容纳最大的单个元素。

## 复用解析器

批量处理 JSON 时，可以让同一个 `Parser` 复用节点、对象字段和数组空间。零值可直接使用。

```go
var p jtree.Parser
for _, data := range documents {
    v, err := p.ParseBytes(data)
    if err != nil {
        return err
    }
    process(v)
}
```

从文件或 HTTP 响应体读取单份 JSON 时，可用 `v, err := p.Decode(reader)`。
它复用输入缓冲区，读取到 EOF 后校验整份文档，根值之后只允许空白。
整份输入仍会保存在内存中；需要逐项处理时请使用 `p.DecodeArray` 或 `p.DecodeEach`。

`p.Parse(text)`、`p.ParseBytes(data)` 和 `p.Decode(reader)` 共用节点缓存。下次调用任一方法时，上次的树和
所有子节点都会失效，即使这次解析失败。需要保留的节点请提前调用 `Clone()`。
`ParseBytes` 会复制输入，返回后即可修改 `data`。已有字符串时可用 `p.Parse` 省去这次复制。

每个 goroutine 使用独立的解析器，使用后不要复制解析器。下一次解析会清理上一份文档
用过的存储，因此大文档之后即使只解析一份小文档，也要承担这次清理开销。
解析器按数组出现的顺序复用缓冲区。长短数组交替出现时，短数组不会缩减已分配的容量。
连续解析时无需手动清理。需要控制缓存生命周期时，可以使用以下方法：

- `p.Reset()` 清除上一份文档的节点引用，保留输入缓冲区容量、节点存储和对象布局缓存。
  适合解析器即将闲置或放回池中时使用。它不会擦除缓冲区中的原始字节。
- `p.Release()` 丢弃全部缓存，等价于 `p = jtree.Parser{}`。适合处理完大文档后
  改为处理小文档。解析器可立即再次使用，实际内存回收由 Go 运行时决定。

两个方法都会使之前返回的树及子节点失效，需要保留的结果请先 `Clone()`。
不要在流式读取回调中或其他协程使用该解析器时调用这两个方法。

## 兼容性测试

[测试工作流](.github/workflows/test.yml) 在 Linux、Windows 和 macOS 上运行测试。
Linux 还覆盖最低支持版本 Go 1.18、386、ARM64、纯 Go 扫描和竞态检测。
本地可用以下命令检查默认实现和纯 Go 实现：

```sh
go test ./...
go test -tags=purego ./...
go vet ./...
```

在 amd64 或 arm64 上可额外对照汇编和纯 Go 扫描结果，检查转义引号、
括号和跨块字符串的处理：

```sh
go test -run '^$' -fuzz '^FuzzBlockScanner$' -fuzztime=30s .
```

## 性能测试

快速取值在跳过无关对象和数组时，amd64 使用 SSE2，arm64 使用 NEON，其他架构使用纯 Go。可在目标机器上对比默认实现和纯 Go 实现：

```sh
go test -run '^$' -bench BenchmarkQuickLarge -benchmem -count 5
go test -tags purego -run '^$' -bench BenchmarkQuickLarge -benchmem -count 5
```

运行以下命令可以查看本库在不同大小文档上的解析、读取及序列化表现：

```sh
go test -run='^$' -bench=BenchmarkJSON -benchmem ./...
```

基准中的 `jtree-reused-parser` 复用了解析器。
路径读取分别测试了字符串路径和逐段访问，前者包含路径解析开销。
一次实测结果见 [BENCHMARK.md](BENCHMARK.md)。
