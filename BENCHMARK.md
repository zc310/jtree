# 性能测试记录

测试环境：Go 1.27.5，linux/amd64，AMD Ryzen 9 5950X。
样本为生成的订单类 JSON：小样本 531 B，中样本 14,776 B，大样本 148,876 B。
除非另有说明，基准使用 `-cpu=1` 单线程运行，每项运行三次取中位数。

```sh
go test -run='^$' -bench='^BenchmarkJSON$' -benchmem -benchtime=300ms -count=3 -cpu=1
```

## 字符串序列化

Go 1.28rc1，Linux amd64，单线程，单次测量。`MarshalTo` 复用足够大的输出缓冲区，
输入为 500 个相同字符串和一个 `null` 组成的数组，计时不含解析。

```sh
go test -run '^$' -bench '^BenchmarkMarshalStrings$' -cpu=1 -benchtime=300ms
```

| 样本 | 优化前 | 直接写入后 | 分配次数（前 → 后） |
| --- | ---: | ---: | ---: |
| 普通 ASCII | 6.19 µs | 5.05 µs | 0 → 0 |
| 换行、引号、反斜杠、制表符 | 74.69 µs | 18.34 µs | 1000 → 0 |
| HTML、中文、表情和 U+2028 | 89.80 µs | 27.95 µs | 1000 → 0 |

## 常见字符串转义

Go 1.28rc1，Linux amd64，单线程，两次测量。预热后用 `Parser.Parse` 解析
包含 500 个带换行、引号、反斜杠和制表符转义的字符串及一个 `null` 的数组。
直接解码常见转义后，耗时从 156.7–160.0 µs 降至 45.5–46.1 µs，
每次解析从约 40 KB、1500 次分配降至 12 KB、500 次分配。
此组样本只包含双字节转义。Unicode 转义另见下表。

```sh
go test -run '^$' -bench '^BenchmarkSimpleEscapes$' -cpu=1 -benchtime=300ms -count=2
```

## 快速取值、Unicode 转义与小对象序列化

Go 1.28rc1，Linux amd64，单线程，单次测量。快速取值直接读取根字符串；
Unicode 数组由 500 个转义的“中文😀”和一个 `null` 组成，复用 `Parser`。
小对象使用 `NewObject` 写入四个字段，再复用 `MarshalTo` 输出缓冲区。

```sh
go test -run '^$' -bench '^Benchmark(QuickEscapes|UnicodeArray|SmallMapMarshal)$' -benchmem -cpu=1 -benchtime=200ms
```

| 场景 | 优化前 | 优化后 | 分配次数（前 → 后） |
| --- | ---: | ---: | ---: |
| `GetBytes` 常见转义 | 317.5 ns | 93.8 ns | 3 → 1 |
| `GetString` 常见转义 | 322.2 ns | 93.1 ns | 3 → 1 |
| `GetBytes` Unicode 转义 | 304.9 ns | 98.9 ns | 3 → 1 |
| `GetString` Unicode 转义 | 314.2 ns | 99.5 ns | 3 → 1 |
| Unicode 数组解析 | 161.4 µs | 46.2 µs | 1500 → 500 |
| 四字段 map 序列化 | 225.8 ns | 146.8 ns | 1 → 0 |

无效 UTF-8 仍由标准库处理。map 存储的对象超过 8 个字段时仍会分配键名切片。

### 快速查找转义键名

Go 1.28rc1，Linux amd64，单线程。`Exists` 在 100 个字段中查找最后一项，
优化前测量一次，优化后取三次中位数。

```sh
go test -run '^$' -bench '^BenchmarkQuickKeys$' -cpu=1 -benchtime=300ms -count=3
```

| 键名 | 优化前 | 逐段比较后 | 分配次数（前 → 后） |
| --- | ---: | ---: | ---: |
| 普通 ASCII | 1.276 µs | 1.319 µs | 0 → 0 |
| `\u0066ield99` | 6.351 µs | 2.738 µs | 100 → 0 |
| `id\ud83d\ude0099` | 8.023 µs | 3.040 µs | 100 → 0 |

### 快速查找时跳过标量

继续使用 `BenchmarkQuickKeys` 查找第 100 个字段，Go 1.28rc1，Linux amd64，
`-cpu=1 -benchtime=250ms`，前后各测一次。全部样本均为 0 B/op。

| 样本 | 优化前 | 优化后 |
| --- | ---: | ---: |
| ASCII 键，值为 `1` | 1321 ns | 1195 ns |
| ASCII 键，十位整数，带空白 | 1897 ns | 1764 ns |
| ASCII 键，十位整数，紧凑格式 | 1816 ns | 1604 ns |
| ASCII 键，值为 `"abc"` | 1839 ns | 1311 ns |
| Unicode 转义键 | 2751 ns | 2633 ns |
| 代理对键 | 2947 ns | 2991 ns |

### 快速读取整数

Go 1.28rc1，Linux amd64，单线程，前后各测一次。`GetInt64` 读取单字段对象的
`id`，缺失样本为 `{}`。带转义的数字字符串仍可能分配解码缓冲区。

```sh
go test -run '^$' -bench '^BenchmarkQuickInteger$' -cpu=1 -benchtime=200ms
```

| 字段值 | 优化前 | 优化后 | 分配次数（前 → 后） |
| --- | ---: | ---: | ---: |
| `12345` | 32.28 ns | 25.61 ns | 0 → 0 |
| `-9223372036854775808` | 52.75 ns | 36.65 ns | 0 → 0 |
| `"1234567890"` | 51.85 ns | 37.53 ns | 0 → 0 |
| `true` | 30.80 ns | 20.53 ns | 1 → 0 |
| `null` | 48.44 ns | 19.59 ns | 1 → 0 |
| `9223372036854775808` | 99.73 ns | 36.24 ns | 2 → 0 |
| 缺失 | 33.92 ns | 7.41 ns | 1 → 0 |

### 从已有树读取整数

Go 1.28rc1，Linux amd64，单线程，前后各测一次。`Get[T]` 从已解析对象读取
一个字段，包含路径查找和类型转换，不含文档解析。切片包含 99 个
`9007199254740993` 和一个 `1`。

```sh
go test -run '^$' -bench '^BenchmarkGetInteger$' -benchmem -cpu=1 -benchtime=250ms
```

| 目标类型 | 优化前 | 直接转换后 | B/op（前 → 后） | 分配次数（前 → 后） |
| --- | ---: | ---: | ---: | ---: |
| `uint64` 最大值 | 228.4 ns | 30.93 ns | 32 → 0 | 2 → 0 |
| `int32` 负数 | 158.7 ns | 18.05 ns | 16 → 0 | 2 → 0 |
| `[]uint64` | 7074 ns | 2187 ns | 6464 → 896 | 18 → 1 |

### 从已有树读取浮点数

Go 1.28rc1，Linux amd64，单线程，前后各测一次。计时包含路径查找和类型转换，
不含文档解析。溢出样本使用 `v.GetFloat("big", -1)` 读取 `1e999`。

```sh
go test -run '^$' -bench '^BenchmarkGetFloat$' -benchmem -cpu=1 -benchtime=250ms
```

| 场景 | 优化前 | 直接转换后 | B/op（前 → 后） | 分配次数（前 → 后） |
| --- | ---: | ---: | ---: | ---: |
| `float32` 读取 `1.25` | 179.3 ns | 27.45 ns | 16 → 0 | 2 → 0 |
| `[]float32` 读取 100 个 `1.25` | 7708 ns | 2129 ns | 2056 → 416 | 15 → 1 |
| `float64` 溢出回退 | 433.0 ns | 65.15 ns | 261 → 53 | 6 → 2 |

### 从已有树读取数字原文

Go 1.28rc1，Linux amd64，单线程，前后各测一次。`Parse` 在计时前完成。
标量为 `18446744073709551616`，数组包含 99 个 `1.2500e+10` 和一个 `-0`。
使用 `Parser.ParseBytes` 时，复制数字文本会产生额外分配。

```sh
go test -run '^$' -bench '^BenchmarkGetNumber$' -benchmem -cpu=1 -benchtime=250ms
```

| 目标类型 | 优化前 | 直接读取后 | B/op（前 → 后） | 分配次数（前 → 后） |
| --- | ---: | ---: | ---: | ---: |
| `json.Number` | 260.7 ns | 12.60 ns | 64 → 0 | 3 → 0 |
| `[]json.Number` | 11322 ns | 764.2 ns | 9400 → 1792 | 118 → 1 |

### 从复用解析器读取文本切片

Go 1.28rc1，Linux amd64，单线程，前后各测一次。`Parser.ParseBytes` 在计时前
完成。字符串数组包含 99 个 `"alpha"` 和一个空字符串；数字样本同上。

```sh
go test -run '^$' -bench '^BenchmarkBorrowedTextSlice$' -benchmem -cpu=1 -benchtime=250ms
```

| 目标类型 | 逐项复制 | 分块复制 | B/op（前 → 后） | 分配次数（前 → 后） |
| --- | ---: | ---: | ---: | ---: |
| `[]string` | 1484 ns | 1278 ns | 2320 → 2304 | 100 → 2 |
| `[]json.Number` | 1947 ns | 1525 ns | 3376 → 2816 | 101 → 2 |

### 带引号的路径

Go 1.28rc1，Linux amd64，单线程，前后各测一次。`Value.Get` 每次解析路径并
查找已有对象中的一个字段，计时不含文档解析。未使用预编译路径。

```sh
go test -run '^$' -bench '^BenchmarkQuotedPath$' -cpu=1 -benchtime=250ms
```

| 路径 | 优化前 | 复用字符串解析逻辑后 | 分配次数（前 → 后） |
| --- | ---: | ---: | ---: |
| `["a.b"]` | 182.2 ns | 31.90 ns | 2 → 0 |
| `["a\"b"]` | 223.8 ns | 66.81 ns | 3 → 1 |
| `["中文"]` | 210.5 ns | 38.55 ns | 2 → 0 |
| `["\u4e2d\u6587"]` | 289.4 ns | 88.40 ns | 3 → 1 |

### 类型化读取的路径查找

Go 1.28rc1，Linux amd64，单线程，前后各测一次。`v.GetInt` 从已解析的树读取，
缺失和类型不匹配均返回默认值。`v.Get` 仍完整解析路径并报告错误。

```sh
go test -run '^$' -bench '^BenchmarkTypedPath$' -cpu=1 -benchtime=200ms
```

| 路径 | 优化前 | 逐段查找后 | 分配次数（前 → 后） |
| --- | ---: | ---: | ---: |
| `id` | 13.03 ns | 13.99 ns | 0 → 0 |
| `user.profile.id` | 61.57 ns | 30.41 ns | 0 → 0 |
| `user.items[0].id` | 68.60 ns | 33.86 ns | 0 → 0 |
| `user.items[-1].id` | 77.55 ns | 38.90 ns | 0 → 0 |
| `a.b.c.d.e.f.g.h.id` | 235.2 ns | 59.43 ns | 1 → 0 |
| `missing.items[0].id` | 37.66 ns | 11.26 ns | 0 → 0 |
| `id.profile.id`（id 为数字） | 441.7 ns | 9.85 ns | 4 → 0 |

### Value.Get 完整路径校验

Go 1.28rc1，Linux amd64，单线程，前后各测一次。`Value.Get` 在查找失败后
仍校验剩余路径。下表均为已有树上的字符串路径查询。

```sh
go test -run '^$' -bench '^BenchmarkValueGetPath$' -cpu=1 -benchtime=200ms
```

| 路径 | 优化前 | 逐段解析后 | B/op（前 → 后） |
| --- | ---: | ---: | ---: |
| `id` | 18.33 ns | 18.52 ns | 0 → 0 |
| `user.profile.id` | 46.87 ns | 48.00 ns | 0 → 0 |
| `user.items[-1].id` | 65.07 ns | 64.49 ns | 0 → 0 |
| `a.b.c.d.e.f.g.h.id` | 222.3 ns | 85.43 ns | 512 → 0 |
| `missing.b.c.d.e.f.g.h.id` | 173.0 ns | 52.69 ns | 512 → 0 |

### 批量读取靠前的字段

Go 1.28rc1，Linux amd64，单线程，前后各测一次。`PathSet.GetManyInto` 复用结果
切片，包含完整 JSON 校验。对象和数组各有 1002 项，所有样本均为 0 B/op。

```sh
go test -run '^$' -bench '^BenchmarkBatchPrefix$' -cpu=1 -benchtime=200ms
```

| 场景 | 优化前 | 优化后 |
| --- | ---: | ---: |
| 对象前两个字段 | 41.70 µs | 12.85 µs |
| 嵌套对象首字段及其父对象的下一字段 | 43.19 µs | 14.42 µs |
| 数组前两项 | 16.19 µs | 6.23 µs |
| 数组首项和末项 `[-1]` | 16.32 µs | 16.77 µs |
| 对象首字段和缺失字段 | 43.40 µs | 32.21 µs |

负下标需要统计数组长度。字段缺失时仍需遍历对象，普通 ASCII 键可直接查表。

### 批量读取负下标

沿用上节的 `BenchmarkBatchPrefix` 命令和 1002 项数组，前后各测一次。
超过最后一个请求的非负下标后停止查表，继续统计数组长度并保留尾部元素的位置。

| 下标 | 优化前 | 优化后 | B/op（前 → 后） | 分配次数（前 → 后） |
| --- | ---: | ---: | ---: | ---: |
| `[0]`、`[-1]` | 16.71 µs | 12.61 µs | 0 → 0 | 0 → 0 |
| `[-1]`、`[-2]` | 16.74 µs | 12.61 µs | 0 → 0 | 0 → 0 |
| `[-100]`、`[-500]` | 17.65 µs | 13.38 µs | 8128 → 4096 | 7 → 1 |
| `[-1]`、`[-1000000]` | 19.57 µs | 12.34 µs | 25153 → 0 | 9 → 0 |

最后一组可根据剩余输入的字节数排除过远的负下标。这个上界可能包含嵌套数组
之后的内容，因此其他越界查询仍可能分配偏移量缓存。

## 批量修改与缓冲区复用

Go 1.28rc1，Linux amd64，单线程，各测一次。输入数组包含 500 个对象和一个
`null`，修改第一个和最后一个对象的 `id` 后删除末尾 `null`。计时包含输入复制、
解析、三次修改和序列化。复用版已预热，输出缓冲区容量充足。

```sh
go test -run '^$' -bench '^BenchmarkBatchBuffers$' -cpu=1 -benchtime=300ms
```

| 接口 | 耗时 | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `EditBytes` | 96.01 µs | 141296 | 32 |
| `Parser.EditBytesInto` | 39.48 µs | 632 | 7 |

## 预编译 JSON Patch 与缓冲区复用

Go 1.28rc1，Linux amd64，单线程，各测一次。目标文档包含 `version` 字段和
由 500 个对象及一个 `null` 组成的 `rows` 数组。六操作补丁 `reusablePatch`
修改顶层字段，保留 `rows`。两组均不计补丁编译时间，计时包含输入复制、
解析、应用补丁和序列化。复用版已预热且输出容量充足。

```sh
go test -run '^$' -bench '^BenchmarkPatchBuffers$' -cpu=1 -benchtime=300ms
```

| 接口 | 耗时 | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `Patch.ApplyBytes` | 101.49 µs | 160088 | 45 |
| `Parser.ApplyPatchBytesInto` | 41.57 µs | 992 | 19 |

## JSON Merge Patch 与缓冲区复用

Go 1.28rc1，Linux amd64，单线程，各测一次。目标包含 500 个对象和一个 `null`
组成的 `rows` 数组。补丁删除 `old`，新增 `tags` 数组和 `active` 布尔值。
计时包含复制、解析两个输入、合并及序列化。复用版已预热且输出容量充足。

```sh
go test -run '^$' -bench '^BenchmarkMergePatchBuffers$' -cpu=1 -benchtime=300ms
```

| 接口 | 耗时 | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `MergePatchBytes` | 98.16 µs | 159880 | 35 |
| `Parser.MergePatchBytesInto` | 39.84 µs | 272 | 4 |

## 嵌套对象差异比较

Go 1.28rc1，Linux amd64，单线程，前后各测一次。两份文档各含 500 个相同的
嵌套对象，仅根对象的 `version` 字段不同。计时包括两份文档的解析和差异生成。
紧凑对象直接遍历已排序字段，map 存储的对象仍需收集并排序键名。

```sh
go test -run '^$' -bench '^BenchmarkDiffObjects$' -cpu=1 -benchtime=300ms
```

| 接口 | 优化前 | 优化后 | B/op（前 → 后） | 分配次数（前 → 后） |
| --- | ---: | ---: | ---: | ---: |
| `Diff` | 639.78 µs | 537.84 µs | 562248 → 498248 | 2090 → 90 |
| `CreatePatch` | 628.27 µs | 541.06 µs | 562336 → 498336 | 2093 → 93 |
| `CreateMergePatch` | 625.68 µs | 542.47 µs | 562488 → 498488 | 2092 → 92 |

### 复用缓冲区生成补丁

沿用上节的 500 个嵌套对象，改用字节切片输入。Go 1.28rc1，Linux amd64，
单线程，各测一次。计时包含输入复制、解析和补丁生成，`Into` 版本已预热。

```sh
go test -run '^$' -bench '^BenchmarkCreatePatchBuffers$' -benchmem -cpu=1 -benchtime=300ms
```

| 接口 | 耗时 | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `CreatePatchBytes` | 579.43 µs | 552856 | 94 |
| `Parser.CreatePatchBytesInto` | 426.32 µs | 124960 | 36 |
| `CreateMergePatchBytes` | 573.55 µs | 553016 | 94 |
| `Parser.CreateMergePatchBytesInto` | 427.67 µs | 125224 | 39 |

### 复用缓冲区生成修改列表

沿用上节的 500 个嵌套对象，仅根字段 `version` 不同。Go 1.28rc1，Linux amd64，
单线程，各测一次。`DiffBytesInto` 已预热，并复用上次的 `[]Change`。计时包含
复制和解析输入，以及生成修改列表。复用版会克隆修改涉及的值以便跨解析调用保留；
变化涉及大子树时，复制成本会增加。

```sh
go test -run '^$' -bench '^BenchmarkDiffBuffers$' -cpu=1 -benchtime=300ms
```

| 接口 | 耗时 | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `DiffBytes` | 617.03 µs | 552776 | 92 |
| `Parser.DiffBytesInto` | 427.62 µs | 124984 | 39 |

## 复用 Reader 输入缓冲区

Go 1.28rc1，Linux amd64，单线程。`BenchmarkDecodeReader` 在预热后重复读取
包含 500 个相同结构对象和一个 `null` 的数组，复用 `strings.Reader`。

```sh
go test -run '^$' -bench '^BenchmarkDecodeReader$' -cpu=1 -benchtime=300ms
```

`Parser.Decode` 在 `strings.Reader` 提供 `WriteTo` 和仅暴露 `Read` 时，
每次分配均从 48 B / 1 次降至 0 B / 0 次。两种路径耗时均约 23–24 µs。
首次解析、缓冲区扩容、转义字符串解码等仍可能产生分配。

## JSON Patch 解析与执行

本节单独使用 Go 1.28rc1、linux/amd64、AMD Ryzen 9 5950X，默认 `-cpu=32`。
测试使用 `compiled_patch_test.go` 中的 `reusablePatch`，包含 `test`、`add`、
`copy`、`replace`、`move` 和 `remove` 各一次。下表为同机两次测量的耗时范围。

```sh
go test -run '^$' -bench '^Benchmark(PatchReuse|CompilePatch)$' -benchmem -benchtime=300ms -count=2
```

| 操作 | 优化前 | 直接解析补丁后 | 分配次数（前 → 后） |
| --- | ---: | ---: | ---: |
| `ApplyPatch` | 11.189–11.207 µs | 2.464–2.494 µs | 129 → 30 |
| `CompilePatch` | 9.925–9.993 µs | 1.558–1.559 µs | 116 → 17 |
| `Patch.Apply` | 1.406–1.415 µs | 1.372–1.377 µs | 26 → 26 |

`ApplyPatch` 包含解析补丁和执行，`CompilePatch` 只编译补丁；`Patch.Apply`
复用已编译的补丁，计时包含目标文档的解析和序列化。目标文档为 `{"version":1}`。

### JSON Patch 的 copy 额度检查

使用同一台机器和 Go 1.28rc1，默认 `-cpu=32`，每项运行两次。只测已编译的
单条 `copy` 操作，源字段为 64 KiB 字符串，目标字段反复覆盖。计时不包括
解析文档、创建事务副本或序列化最终结果。

```sh
go test -run '^$' -bench '^BenchmarkPatchCopy$' -benchmem -benchtime=250ms -count=2
```

| 样本 | 序列化后计数 | 直接计数 | 每次分配字节数（前 → 后） |
| --- | ---: | ---: | ---: |
| 普通 ASCII | 29.79 µs | 20.85–21.28 µs | 约 74 KB → 48 B |
| 含大量 `<`、`>`、换行 | 332–342 µs | 59–60 µs | 约 568 KB → 48 B |
| 同一转义样本，剩余额度 1 KiB | 330–338 µs | 20–21 ns | 约 568 KB → 0 B |

最后一项的原始字符串已经超过剩余额度，读取长度即可判定失败。复杂对象仍需
遍历节点，成功复制数组和对象也需要为副本分配内存。

## 解析与读取

| 样本 | `ParseBytes` | 复用 `Parser` | `Parse(string)` | 标准库 `Decoder` | 解析并读取 `items[2].name` |
| --- | ---: | ---: | ---: | ---: | ---: |
| 531 B | 2.598 µs | 1.432 µs | 2.274 µs | 14.806 µs | 2.467 µs |
| 14,776 B | 69.169 µs | 42.810 µs | 66.597 µs | 399.858 µs | 73.436 µs |
| 148,876 B | 887.633 µs | 419.076 µs | 800.893 µs | 4,346.998 µs | 864.526 µs |

标准库 `Decoder` 使用 `UseNumber` 解码为 `any`（`map`/`[]any`）；本库解析为
`*Value` 节点树。复用 `Parser` 时，上次返回的节点树会在下次解析开始后失效，
需要保留时请先 `Clone()`。

解析分配（`B/op` / `allocs/op`）：

| 样本 | `ParseBytes` | 复用 `Parser` | `Parse(string)` |
| --- | ---: | ---: | ---: |
| 531 B | 3,936 B / 12 | 576 B / 1 | 3,360 B / 11 |
| 14,776 B | 111,064 B / 219 | 16,394 B / 1 | 94,683 B / 218 |
| 148,876 B | 1,026,744 B / 2,110 | 156,715 B / 4 | 871,455 B / 2,109 |

`Parse(string)` 的字符串和数字文本直接引用不可变输入；`ParseBytes` 会复制这些
内容，因此调用方可以直接重用输入切片。

已解析节点上的字段读取：

| 访问方式 | 耗时 | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| 字符串路径 `Get("items[2].name")` | 约 45.2 ns | 0 | 0 |
| `Lookup` / `At` 逐段访问 | 约 19.1 ns | 0 | 0 |

前者包含解析路径字符串的开销；两者都不重新解析 JSON。

## 序列化

| 样本 | `json.Marshal(value)` | `value.MarshalJSON()` |
| --- | ---: | ---: |
| 531 B | 1.535 µs（1,200 B，3 allocs） | 0.578 µs（624 B，2 allocs） |
| 14,776 B | 39.042 µs（32,817 B，3 allocs） | 15.504 µs（16,432 B，2 allocs） |
| 148,876 B | 419.734 µs（311,351 B，3 allocs） | 174.937 µs（155,696 B，2 allocs） |

两种方式都会生成新的输出缓冲区，并按字典序输出对象键，与 `encoding/json`
的确定性输出一致。

## 流式读写与缓冲区复用

14,776 B 样本：

```sh
go test -run='^$' -bench='^BenchmarkJSONIO$' -benchmem -benchtime=300ms -count=3 -cpu=1
```

| 操作 | 耗时 | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `Decode`（`bytes.Reader`，支持 `io.WriterTo`） | 81.559 µs | 111,096 | 220 |
| `Decode`（包装隐藏 `io.WriterTo`） | 80.797 µs | 111,100 | 220 |
| `MarshalTo` 复用调用方缓冲区 | 12.899 µs | 0 | 0 |
| `Encode` 写入 `io.Discard` | 16.975 µs | 16,384 | 1 |

`MarshalTo` 的基准在计时前分配了足够的容量；需要扩容、对 map 的键排序或
处理特殊转义时仍可能分配内存。

## 其他基准

### 小值

```sh
go test -run='^$' -bench='^BenchmarkSmallValues$' -benchmem -benchtime=300ms -count=3 -cpu=1
```

| 操作 | 耗时 | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `ParseBytes("[1,2,3]")` | 147.2 ns | 224 | 4 |
| `Set("a", 1)` | 57.9 ns | 48 | 1 |
| `Set("a", "hello")` | 63.2 ns | 48 | 1 |
| `Set("a", 1e21)` | 109.7 ns | 53 | 2 |

### 频繁变化的字段顺序

`BenchmarkChangingKeys` 解析 100 个两种字段顺序交替出现的小对象，末尾为
`null`，复用同一个 `Parser`：

| 耗时 | 吞吐 | B/op | allocs/op |
| ---: | ---: | ---: | ---: |
| 24.088 µs | 224.42 MB/s | 6,149 | 1 |

`Parser` 在前 16 层各缓存最多两种小对象字段顺序，键名逐个匹配，未匹配的部分
按常规流程解析。字段变化频繁、转义较多或对象超过 8 个字段时，缓存收益会减小。

### 并行序列化

`BenchmarkMarshalParallel` 使用 `json.Marshal(value)` 并发序列化同一棵已解析的树，
默认 32 个逻辑 CPU：

```sh
go test -run='^$' -bench='^BenchmarkMarshalParallel$' -benchmem -benchtime=300ms -count=3
```

| 样本 | 耗时 | 吞吐 | B/op | allocs/op |
| --- | ---: | ---: | ---: | ---: |
| 531 B | 345.4 ns | 1,537.29 MB/s | 1,201 | 3 |
| 14,776 B | 6.004 µs | 2,461.22 MB/s | 32,887 | 3 |
| 148,876 B | 34.913 µs | 4,264.19 MB/s | 311,817 | 3 |

## 说明

- 本库的 JSON 解析以 `encoding/json` 为语法和 Unicode 兼容目标，但错误文本
  不保证逐字一致。测试通过与标准库的随机对照验证接受、拒绝和解析结果。
- 以上结果仅适用于所列机器、样本和操作，不包含修改性能。
