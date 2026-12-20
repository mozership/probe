package loosening

// itemKey is what a job or a step is known by when the versions of a
// workflow are matched.
type itemKey struct {
	id, name, uses string
}

// match pairs the items of head with those of base: by id first, then by
// name, and the items with neither by the action they use, each in their
// order. pairs holds, for each item of head, the index of its item in base,
// or -1 for one that base does not have; removed are the indexes of the
// items of base that head does not have, in their order.
func match[T any](base, head []T, key func(T) itemKey) (pairs, removed []int) {
	pairs = make([]int, len(head))
	for i := range pairs {
		pairs[i] = -1
	}
	taken := make([]bool, len(base))
	bk := make([]itemKey, len(base))
	for i, b := range base {
		bk[i] = key(b)
	}

	pass := func(same func(b, h itemKey) bool) {
		for i, h := range head {
			if pairs[i] >= 0 {
				continue
			}
			hk := key(h)
			for j := range base {
				if !taken[j] && same(bk[j], hk) {
					pairs[i] = j
					taken[j] = true
					break
				}
			}
		}
	}
	pass(func(b, h itemKey) bool { return h.id != "" && b.id == h.id })
	pass(func(b, h itemKey) bool { return h.name != "" && b.name == h.name })
	pass(func(b, h itemKey) bool {
		return b.id == "" && b.name == "" && h.id == "" && h.name == "" && b.uses == h.uses
	})

	for j, t := range taken {
		if !t {
			removed = append(removed, j)
		}
	}
	return pairs, removed
}
