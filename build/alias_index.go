package build

type aliasSource uint8

const (
	aliasNone aliasSource = iota
	aliasLive
	aliasCandidate
)

type aliasEntry struct {
	record *managedRecord // Borrowed strong reference, never a second owner.
	source aliasSource
}

type aliasIndex map[objectIdentity]aliasEntry

// lookup lazily seeds every live record, including records about to retire.
// Invalid identities and entirely borrowed staging never allocate a table.
func (index *aliasIndex) lookup(value any, live []*managedRecord) aliasSource {
	key, ok := objectKey(value)
	if !ok {
		return aliasNone
	}
	if *index == nil {
		*index = make(aliasIndex)
		for _, r := range live {
			if key, ok := objectKey(r.value); ok {
				(*index)[key] = aliasEntry{record: r, source: aliasLive}
			}
		}
	}
	return (*index)[key].source
}

// addCandidate follows a successful lookup and acquisition by recordOwner.
func (index *aliasIndex) addCandidate(r *managedRecord) {
	if key, ok := objectKey(r.value); ok {
		(*index)[key] = aliasEntry{record: r, source: aliasCandidate}
	}
}
