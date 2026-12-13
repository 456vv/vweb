// builtin/copy_unexported_test.go
//
// 回归测试：VW-05 CopyStruct* 强制写未导出字段。
// 修复后：
//   - CopyStruct / CopyStructDeep 仅复制可导出字段，未导出字段（含锁等运行时状态）不被写入；
//   - CopyStructUnexported / CopyStructDeepUnexported 显式允许 unsafe 写入未导出字段（仅可信代码）。
package builtin

import (
	"sync"
	"testing"
)

type priv struct {
	x int // 未导出
	Y int
}

// TestCopyStructSkipsUnexported 验证 CopyStruct 不再写入未导出字段（原漏洞行为回归）。
func TestCopyStructSkipsUnexported(t *testing.T) {
	dst := priv{x: 7, Y: 1}
	src := priv{x: 42, Y: 2}
	if err := CopyStruct(&dst, src, nil); err != nil {
		t.Fatal(err)
	}
	if dst.x != 7 {
		t.Fatalf("x=%d，CopyStruct 不应写入未导出字段（应保持 7）", dst.x)
	}
	if dst.Y != 2 {
		t.Fatalf("Y=%d，导出字段应正常复制", dst.Y)
	}
}

// TestCopyStructUnexportedWrites 验证 CopyStructUnexported 仍可显式写入未导出字段。
func TestCopyStructUnexportedWrites(t *testing.T) {
	dst := priv{Y: 1}
	src := priv{x: 42, Y: 2}
	if err := CopyStructUnexported(&dst, src, nil); err != nil {
		t.Fatal(err)
	}
	if dst.x != 42 {
		t.Fatalf("x=%d，CopyStructUnexported 应写入未导出字段", dst.x)
	}
}

type privNested struct {
	Pub priv // 导出嵌套字段
	p   priv // 未导出嵌套字段（应整体跳过）
	P   *priv
}

// TestCopyStructDeepSkipsUnexported 验证深拷贝同样跳过未导出字段（含指针目标与未导出嵌套）。
func TestCopyStructDeepSkipsUnexported(t *testing.T) {
	dst := privNested{Pub: priv{x: 7, Y: 1}, p: priv{x: 17, Y: 11}, P: &priv{x: 8, Y: 2}}
	src := privNested{Pub: priv{x: 42, Y: 3}, p: priv{x: 52, Y: 13}, P: &priv{x: 43, Y: 4}}
	if err := CopyStructDeep(&dst, src, nil); err != nil {
		t.Fatal(err)
	}
	if dst.Pub.x != 7 {
		t.Fatalf("Pub.x=%d，深拷贝不应写入未导出字段", dst.Pub.x)
	}
	if dst.Pub.Y != 3 {
		t.Fatalf("Pub.Y=%d，导出字段应被复制", dst.Pub.Y)
	}
	if dst.p.x != 17 || dst.p.Y != 11 {
		t.Fatalf("p=%+v，未导出嵌套字段应整体跳过", dst.p)
	}
	if dst.P.x != 8 {
		t.Fatalf("P.x=%d，指针目标未导出字段不应被写", dst.P.x)
	}
	if dst.P.Y != 4 {
		t.Fatalf("P.Y=%d，指针目标导出字段应被复制", dst.P.Y)
	}
	if dst.P == src.P {
		t.Fatal("深拷贝不应共享指针")
	}
}

// TestCopyStructDeepUnexportedWrites 验证 CopyStructDeepUnexported 可写嵌套未导出字段。
func TestCopyStructDeepUnexportedWrites(t *testing.T) {
	dst := privNested{Pub: priv{Y: 1}}
	src := privNested{Pub: priv{x: 42, Y: 2}}
	if err := CopyStructDeepUnexported(&dst, src, nil); err != nil {
		t.Fatal(err)
	}
	if dst.Pub.x != 42 {
		t.Fatalf("Pub.x=%d，CopyStructDeepUnexported 应写入未导出字段", dst.Pub.x)
	}
	if dst.Pub.Y != 2 {
		t.Fatalf("Pub.Y=%d，导出字段应被复制", dst.Pub.Y)
	}
}

type withOnce struct {
	once sync.Once // 未导出，带状态
	Y    int
}

// TestCopyStructSkipsOnceState 验证未导出 sync.Once 状态不被复制：
// 修复前会复制"已执行"状态，导致新副本的 Do 永不执行（静默失效）。
func TestCopyStructSkipsOnceState(t *testing.T) {
	src := withOnce{}
	src.once.Do(func() {})

	dst := withOnce{}
	if err := CopyStruct(&dst, src, nil); err != nil {
		t.Fatal(err)
	}
	ran := false
	dst.once.Do(func() { ran = true })
	if !ran {
		t.Fatal("CopyStruct 不应复制已使用的 sync.Once 状态")
	}

	// CopyStructUnexported 会复制状态（危险行为，但属显式 opt-in）
	dst2 := withOnce{}
	if err := CopyStructUnexported(&dst2, src, nil); err != nil {
		t.Fatal(err)
	}
	ran = false
	dst2.once.Do(func() { ran = true })
	if ran {
		t.Fatal("CopyStructUnexported 复制了已使用的 sync.Once 状态（预期，仅证明行为差异）")
	}
}
