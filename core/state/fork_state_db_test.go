package state

import (
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/params"
	"github.com/holiman/uint256"
)

type forkStorageProvider struct {
	value    common.Hash
	imported bool
	revision int
}

func (p *forkStorageProvider) ImportStateObject(common.Address, int) (*uint256.Int, uint64, []byte, *RemoteStateError) {
	return uint256.NewInt(1), 1, nil, nil
}
func (p *forkStorageProvider) ImportStorageAt(_ common.Address, _ common.Hash, revision int) (common.Hash, *RemoteStorageError) {
	if p.imported {
		return common.Hash{}, &RemoteStorageError{CannotQueryDirtySlot: true}
	}
	p.imported, p.revision = true, revision
	return p.value, nil
}
func (p *forkStorageProvider) MarkSlotWritten(_ common.Address, _ common.Hash, revision int) {
	p.imported, p.revision = true, revision
}
func (*forkStorageProvider) MarkContractDeployed(common.Address, int) {}
func (p *forkStorageProvider) NotifyRevertedToSnapshot(revision int) {
	if p.revision > revision {
		p.imported = false
	}
}

func TestForkStateStorageCurrentAndCommitted(t *testing.T) {
	addr, key := common.Address{1}, common.Hash{1}
	original, changed := common.Hash{2}, common.Hash{3}
	provider := &forkStorageProvider{value: original}
	db, err := NewForkedStateDb(types.EmptyRootHash, NewDatabaseForTesting(), provider)
	if err != nil {
		t.Fatal(err)
	}
	check := func(current, committed common.Hash) {
		t.Helper()
		gotCurrent, gotCommitted := db.GetStateAndCommittedState(addr, key)
		if gotCurrent != current || gotCommitted != committed {
			t.Fatalf("storage = (%x, %x), want (%x, %x)", gotCurrent, gotCommitted, current, committed)
		}
	}
	check(original, original)
	check(original, original)
	snapshot := db.Snapshot()
	db.SetState(addr, key, changed)
	check(changed, original)
	db.SetState(addr, key, common.Hash{})
	check(common.Hash{}, original)
	db.RevertToSnapshot(snapshot)
	check(original, original)
	db.SetState(addr, key, changed)
	db.Finalise(params.Rules{IsEIP158: true})
	check(changed, changed)
}

func TestForkStateStorageWriteBeforeRead(t *testing.T) {
	addr, key := common.Address{1}, common.Hash{1}
	original, changed := common.Hash{2}, common.Hash{3}
	provider := &forkStorageProvider{value: original}
	db, err := NewForkedStateDb(types.EmptyRootHash, NewDatabaseForTesting(), provider)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := db.Snapshot()
	db.SetState(addr, key, changed)
	current, committed := db.GetStateAndCommittedState(addr, key)
	if current != changed || committed != original {
		t.Fatalf("storage = (%x, %x), want (%x, %x)", current, committed, changed, original)
	}
	db.RevertToSnapshot(snapshot)
	current, committed = db.GetStateAndCommittedState(addr, key)
	if current != original || committed != original {
		t.Fatalf("reverted storage = (%x, %x), want (%x, %x)", current, committed, original, original)
	}
}

func TestForkTracerViewSuppressesAccessListReads(t *testing.T) {
	addr, key, value := common.Address{1}, common.Hash{1}, common.Hash{2}
	db, err := NewForkedStateDb(types.EmptyRootHash, NewDatabaseForTesting(), &forkStorageProvider{value: value})
	if err != nil {
		t.Fatal(err)
	}
	view := NewTracerView(db)
	// The view must retain fork reads, not silently read the empty local database.
	if got := view.GetBalance(addr); got.Uint64() != 1 {
		t.Fatalf("remote balance = %s, want 1", got)
	}
	if got := view.GetState(addr, key); got != value {
		t.Fatalf("remote storage = %x, want %x", got, value)
	}
	db.Finalise(params.Rules{IsEIP158: true})
	for range 2 {
		// Prepare replaces the access list each transaction. An existing view must
		// suspend the current list and restore it for subsequent execution reads.
		db.Prepare(params.Rules{IsAmsterdam: true}, common.Address{}, common.Address{}, nil, nil, nil)
		list := db.stateAccessList
		view.GetBalance(addr)
		view.GetState(addr, key)
		if len(list.Accounts) != 0 {
			t.Fatalf("tracer reads added %d accounts to block access list", len(list.Accounts))
		}
		if db.stateAccessList != list {
			t.Fatal("tracer did not restore the execution access list")
		}
		db.GetState(addr, key)
		account := list.Accounts[addr]
		if account == nil {
			t.Fatal("execution account read was not recorded")
		}
		if _, ok := account.StorageReads[key]; !ok {
			t.Fatal("execution storage read was not recorded")
		}
	}
}
