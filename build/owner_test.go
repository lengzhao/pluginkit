package build

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

type ownerProbe struct {
	name     string
	events   *[]string
	err      error
	contexts *[]context.Context
}

func (p *ownerProbe) Close(ctx context.Context) error {
	*p.events = append(*p.events, p.name)
	if p.contexts != nil {
		*p.contexts = append(*p.contexts, ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		d, ok := ctx.Deadline()
		if !ok || time.Until(d) < 4*time.Second || time.Until(d) > 5*time.Second {
			return errors.New("invalid cleanup deadline")
		}
	}
	return p.err
}
func ownerRecord(name string, events *[]string, err error) *managedRecord {
	return &managedRecord{id: name, use: "test/owner", value: &ownerProbe{name: name, events: events, err: err}}
}
func TestOwnerCloseOnceReverseOrder(t *testing.T) {
	var events []string
	o := &recordOwner{}
	o.add(ownerRecord("dep", &events, nil))
	o.add(ownerRecord("consumer", &events, outcomeCleanup))
	first := o.close()
	second := o.close()
	if !reflect.DeepEqual(events, []string{"consumer", "dep"}) || len(first) != 1 || len(second) != 1 || !errors.Is(first[0].legacyError(), outcomeCleanup) {
		t.Fatal(events, first, second)
	}
}
func TestOwnerCleanupContext(t *testing.T) {
	var events []string
	var contexts []context.Context
	o := &recordOwner{}
	for _, name := range []string{"a", "b"} {
		o.add(&managedRecord{id: name, value: &ownerProbe{name: name, events: &events, contexts: &contexts}})
	}
	if failures := o.close(); len(failures) != 0 {
		t.Fatal(failures)
	}
	if len(contexts) != 2 || contexts[0] == contexts[1] {
		t.Fatal("cleanup contexts not independent")
	}
}
func TestOwnerTakeDisarmsClose(t *testing.T) {
	var events []string
	source := &recordOwner{}
	source.add(ownerRecord("node", &events, nil))
	dest := &recordOwner{records: source.take()}
	source.close()
	if len(events) != 0 {
		t.Fatal(events)
	}
	dest.close()
	dest.close()
	if !reflect.DeepEqual(events, []string{"node"}) {
		t.Fatal(events)
	}
}
func TestOwnershipPartition(t *testing.T) {
	var events []string
	reused := ownerRecord("reused", &events, nil)
	retired := ownerRecord("retired", &events, nil)
	created := ownerRecord("new", &events, nil)
	old := &recordOwner{records: []*managedRecord{reused, retired}}
	candidate := &recordOwner{records: []*managedRecord{created}}
	transfer := partitionOwnership(old, candidate, []*managedRecord{reused, created})
	active, obsolete := transfer.commit()
	old.close()
	candidate.close()
	if len(events) != 0 {
		t.Fatal(events)
	}
	obsolete.close()
	active.close()
	if !reflect.DeepEqual(events, []string{"retired", "new", "reused"}) {
		t.Fatal(events)
	}
}
func TestOwnershipPartitionRejectsInvalidSets(t *testing.T) {
	for _, mode := range []string{"duplicate", "unknown", "missing candidate"} {
		t.Run(mode, func(t *testing.T) {
			var events []string
			a := ownerRecord("a", &events, nil)
			b := ownerRecord("b", &events, nil)
			next := []*managedRecord{a, b}
			switch mode {
			case "duplicate":
				next = []*managedRecord{a, b, b}
			case "unknown":
				next = []*managedRecord{a, b, ownerRecord("foreign", &events, nil)}
			case "missing candidate":
				next = []*managedRecord{a}
			}
			defer func() {
				if recover() == nil {
					t.Fatal("invalid ownership silently accepted")
				}
			}()
			partitionOwnership(&recordOwner{records: []*managedRecord{a}}, &recordOwner{records: []*managedRecord{b}}, next)
		})
	}
}

func TestOwnershipPreparationIsNonMutatingAndPublicationAllocatesNothing(t *testing.T) {
	transfers := make([]ownershipTransfer, 101)
	for i := range transfers {
		var events []string
		a := ownerRecord("old", &events, nil)
		b := ownerRecord("new", &events, nil)
		old := &recordOwner{records: []*managedRecord{a}}
		candidate := &recordOwner{records: []*managedRecord{b}}
		transfers[i] = partitionOwnership(old, candidate, []*managedRecord{b})
		if old.done || candidate.done || len(old.records) != 1 || len(candidate.records) != 1 {
			t.Fatal("preparation transferred ownership before publication")
		}
	}
	index := 0
	if allocs := testing.AllocsPerRun(100, func() { transfers[index].commit(); index++ }); allocs != 0 {
		t.Fatalf("publication allocated %g objects", allocs)
	}
}
