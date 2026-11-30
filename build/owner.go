package build

import (
	"context"
	"github.com/lengzhao/pluginkit"
	"time"
)

// recordOwner is a serially used resource scope. Borrowed records never enter
// records. take transfers ownership; close records facts exactly once.
type recordOwner struct {
	records []*managedRecord
	done    bool
	cleanup []failureRecord
}

func (o *recordOwner) add(r *managedRecord) {
	if o.done {
		panic("pluginkit: add to inactive owner")
	}
	o.records = append(o.records, r)
}
func (o *recordOwner) take() []*managedRecord {
	if o.done {
		panic("pluginkit: transfer inactive owner")
	}
	records := o.records
	o.records = nil
	o.done = true
	return records
}
func (o *recordOwner) close() []failureRecord {
	if o.done {
		return o.cleanup
	}
	o.done = true
	for i := len(o.records) - 1; i >= 0; i-- {
		r := o.records[i]
		if err := closeRuntimeValue(r.value); err != nil {
			o.cleanup = append(o.cleanup, captureFailure(failureMeta{stage: StageClose, field: r.id, id: r.id, use: r.use, annotate: true}, err, nil, roleCleanup))
		}
	}
	o.records = nil
	return o.cleanup
}

// Partition only record identities. All next records must come from one source,
// all candidate records must be adopted, and next order must be dependency-first.
// It performs no plugin calls; violations are internal programming errors.
func partitionOwnership(old, candidate *recordOwner, nextOrder []*managedRecord) (active, retired *recordOwner) {
	available := make(map[*managedRecord]bool, len(old.records)+len(candidate.records))
	for _, r := range old.records {
		if available[r] {
			panic("pluginkit: duplicate old ownership")
		}
		available[r] = true
	}
	for _, r := range candidate.records {
		if available[r] {
			panic("pluginkit: duplicate candidate ownership")
		}
		available[r] = true
	}
	selected := make(map[*managedRecord]bool, len(nextOrder))
	for _, r := range nextOrder {
		if !available[r] || selected[r] {
			panic("pluginkit: invalid next ownership")
		}
		selected[r] = true
	}
	for _, r := range candidate.records {
		if !selected[r] {
			panic("pluginkit: lost candidate ownership")
		}
	}
	active = &recordOwner{records: append([]*managedRecord(nil), nextOrder...)}
	retired = &recordOwner{}
	for _, r := range old.take() {
		if !selected[r] {
			retired.add(r)
		}
	}
	candidate.take()
	return active, retired
}
func cleanupInstances(records []failureRecord) []InstanceError {
	var result []InstanceError
	for _, f := range records {
		result = append(result, InstanceError{ID: f.meta.id, Err: f.cause})
	}
	return result
}

func closeRuntimeValue(value any) error {
	if isNil(value) {
		return nil
	}
	if c, ok := value.(pluginkit.Closer); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return c.Close(ctx)
	}
	return nil
}
