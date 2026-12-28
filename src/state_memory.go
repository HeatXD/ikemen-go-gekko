package main

import (
	"fmt"
	"math"
	"math/bits"
	"reflect"
	"sync"
	"sync/atomic"
	"unsafe"
)

const slabBytes = 16 * 1024

type slab[T any] struct {
	chunks [][]T
	chunk  int
	used   int
}

func (s *slab[T]) reset() {
	s.chunk, s.used = 0, 0
}

func (s *slab[T]) take(n int) []T {
	for ; s.chunk < len(s.chunks); s.chunk, s.used = s.chunk+1, 0 {
		if c := s.chunks[s.chunk]; s.used+n <= len(c) {
			start := s.used
			s.used += n
			return c[start:s.used:s.used]
		}
	}
	size := Max(n, 1)
	if last := len(s.chunks) - 1; last >= 0 {
		size = Max(size, 2*len(s.chunks[last]))
	} else {
		var item T
		size = Max(size, slabBytes/Max(int(reflect.TypeOf(&item).Elem().Size()), 1))
	}
	s.chunks = append(s.chunks, make([]T, size))
	s.used = n
	return s.chunks[s.chunk][:n:n]
}

func (s *slab[T]) one() *T {
	return &s.take(1)[0]
}

func (s *slab[T]) copyOf(src []T) []T {
	if src == nil {
		return nil
	}
	dst := s.take(len(src))
	copy(dst, src)
	return dst
}

type stateMemory struct {
	heapPalFX    bool
	chars        slab[Char]
	charPointers slab[*Char]
	animations   slab[Animation]
	palfx        slab[PalFX]
	afterImages  slab[AfterImage]
	sprites      slab[*SpriteData]
	explods      slab[Explod]
	explodPtrs   slab[*Explod]
	projs        slab[Projectile]
	projPtrs     slab[*Projectile]
	texts        slab[TextSprite]
	textPtrs     slab[*TextSprite]
	commandLists slab[CommandList]
	commands     slab[commandTimers]
	buffers      slab[InputBuffer]
	readers      slab[InputReader]
	overrides    slab[ClsnOverride]
	strings      slab[string]
	values       slab[BytecodeValue]
	expressions  slab[BytecodeExp]
	opcodes      slab[OpCode]
	int32s       slab[int32]
	float32s     slab[float32]
	uint32s      slab[uint32]
	bools        slab[bool]
	pairs        slab[[2]int32]
	intPairs     slab[[2]int]
	floatPairs   slab[[2]float32]
	music        slab[*bgMusic]
	stageBgs     slab[stageRollbackBgState]
}

func (m *stateMemory) reset() {
	m.chars.reset()
	m.charPointers.reset()
	m.animations.reset()
	m.palfx.reset()
	m.afterImages.reset()
	m.sprites.reset()
	m.explods.reset()
	m.explodPtrs.reset()
	m.projs.reset()
	m.projPtrs.reset()
	m.texts.reset()
	m.textPtrs.reset()
	m.commandLists.reset()
	m.commands.reset()
	m.buffers.reset()
	m.readers.reset()
	m.overrides.reset()
	m.strings.reset()
	m.values.reset()
	m.expressions.reset()
	m.opcodes.reset()
	m.int32s.reset()
	m.float32s.reset()
	m.uint32s.reset()
	m.bools.reset()
	m.pairs.reset()
	m.intPairs.reset()
	m.floatPairs.reset()
	m.music.reset()
	m.stageBgs.reset()
}

func (m *stateMemory) newPalFX() *PalFX {
	if m.heapPalFX {
		return &PalFX{}
	}
	return m.palfx.one()
}

func cloneSlice[T any](src []T) []T {
	if src == nil {
		return nil
	}
	dst := make([]T, len(src))
	copy(dst, src)
	return dst
}

func cloneMap[K comparable, V any](src map[K]V) map[K]V {
	dst := make(map[K]V, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

const varTableSize = 1024

type varTable[T int32 | float32] struct {
	low  []T
	set  [varTableSize / 64]uint64
	high map[int32]T
}

func newVarTable[T int32 | float32](src map[int32]T) (t varTable[T]) {
	for i, v := range src {
		t.put(i, v)
	}
	return
}

func (t *varTable[T]) get(i int32) T {
	if uint32(i) < uint32(len(t.low)) {
		return t.low[i]
	}
	return t.high[i]
}

func (t *varTable[T]) has(i int32) bool {
	if uint32(i) < varTableSize {
		return t.set[i/64]&(1<<(i%64)) != 0
	}
	_, ok := t.high[i]
	return ok
}

func (t *varTable[T]) put(i int32, v T) {
	if uint32(i) >= varTableSize {
		if t.high == nil {
			t.high = make(map[int32]T)
		}
		t.high[i] = v
		return
	}
	if int(i) >= len(t.low) {
		size := Min(Max(i+1, 2*int32(len(t.low)), 8), varTableSize)
		low := make([]T, size)
		copy(low, t.low)
		t.low = low
	}
	t.low[i] = v
	t.set[i/64] |= 1 << (i % 64)
}

func (t *varTable[T]) remove(i int32) {
	if uint32(i) >= varTableSize {
		delete(t.high, i)
	} else if int(i) < len(t.low) {
		t.low[i] = 0
		t.set[i/64] &^= 1 << (i % 64)
	}
}

func (t *varTable[T]) keys(first, last int32) (keys []int) {
	for word, set := range t.set {
		for ; set != 0; set &= set - 1 {
			if i := int32(word*64 + bits.TrailingZeros64(set)); i >= first && i <= last {
				keys = append(keys, int(i))
			}
		}
	}
	for i := range t.high {
		if i >= first && i <= last {
			keys = append(keys, int(i))
		}
	}
	return
}

func (t varTable[T]) toMap() map[int32]T {
	m := make(map[int32]T)
	for _, i := range t.keys(-1<<31, 1<<31-1) {
		m[int32(i)] = t.get(int32(i))
	}
	return m
}

func (t varTable[T]) String() string {
	return fmt.Sprint(t.toMap())
}

func (t varTable[T]) clone(m *slab[T]) varTable[T] {
	if m != nil {
		t.low = m.copyOf(t.low)
	} else {
		t.low = cloneSlice(t.low)
	}
	if len(t.high) > 0 {
		t.high = cloneMap(t.high)
	} else {
		t.high = nil
	}
	return t
}

func sameMap[K comparable, V any](a, b map[K]V) bool {
	return reflect.ValueOf(a).Pointer() == reflect.ValueOf(b).Pointer()
}

type nameTable struct {
	ids   map[string]int32
	names []string
}

var (
	mapNames     atomic.Pointer[nameTable]
	mapNamesLock sync.Mutex
)

func init() {
	mapNames.Store(&nameTable{})
}

func mapNameID(name string) int32 {
	if id, ok := mapNames.Load().ids[name]; ok {
		return id
	}
	mapNamesLock.Lock()
	defer mapNamesLock.Unlock()
	old := mapNames.Load()
	if id, ok := old.ids[name]; ok {
		return id
	}
	id := int32(len(old.names))
	next := &nameTable{cloneMap(old.ids), append(cloneSlice(old.names), name)}
	next.ids[name] = id
	mapNames.Store(next)
	return id
}

type mapTable struct {
	values varTable[float32]
}

func newMapTable(src map[string]float32) (t mapTable) {
	for k, v := range src {
		t.put(k, v)
	}
	return
}

func (t *mapTable) size() int {
	return len(t.values.keys(0, math.MaxInt32))
}

func (t *mapTable) lookup(key string) (float32, bool) {
	id, ok := mapNames.Load().ids[key]
	if !ok || !t.values.has(id) {
		return 0, false
	}
	return t.values.get(id), true
}

func (t *mapTable) get(key string) float32 {
	v, _ := t.lookup(key)
	return v
}

func (t *mapTable) put(key string, v float32) {
	t.values.put(mapNameID(key), v)
}

func (t *mapTable) each(f func(string, float32)) {
	names := mapNames.Load().names
	for _, id := range t.values.keys(0, math.MaxInt32) {
		f(names[id], t.values.get(int32(id)))
	}
}

func (t *mapTable) toMap() map[string]float32 {
	m := make(map[string]float32)
	t.each(func(k string, v float32) { m[k] = v })
	return m
}

func (t *mapTable) clone(m *slab[float32]) mapTable {
	return mapTable{t.values.clone(m)}
}

type nameCache[V any] struct {
	source map[string]V
	value  V
}

func (c *nameCache[V]) get(source map[string]V, name string) (V, bool) {
	if c.source != nil && *(*unsafe.Pointer)(unsafe.Pointer(&c.source)) == *(*unsafe.Pointer)(unsafe.Pointer(&source)) {
		return c.value, true
	}
	v, ok := source[name]
	if ok {
		c.source, c.value = source, v
	}
	return v, ok
}

type poolEntry struct {
	mapID    int32
	setID    int32
	command  nameCache[int]
	constant nameCache[float32]
}
