package vm

import (
	"bytes"
	"errors"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/state"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/params"
	"github.com/holiman/uint256"
)

func TestMedusaInitCodeSizeOverride(t *testing.T) {
	for _, test := range []struct {
		name  string
		gas   gasFunc
		rules params.Rules
		limit uint64
	}{
		{"CREATE Shanghai", gasCreateEip3860, params.Rules{IsShanghai: true}, params.MaxInitCodeSize},
		{"CREATE2 Shanghai", gasCreate2Eip3860, params.Rules{IsShanghai: true}, params.MaxInitCodeSize},
		{"CREATE Amsterdam", gasCreateEip8037, params.Rules{IsAmsterdam: true}, params.MaxInitCodeSizeAmsterdam},
		{"CREATE2 Amsterdam", gasCreate2Eip8037, params.Rules{IsAmsterdam: true}, params.MaxInitCodeSizeAmsterdam},
	} {
		t.Run(test.name, func(t *testing.T) {
			stack := newStackForTesting()
			stack.push(uint256.NewInt(test.limit + 1))
			stack.push(new(uint256.Int))
			stack.push(new(uint256.Int))
			evm := &EVM{chainRules: test.rules}
			if _, err := test.gas(evm, nil, stack, NewMemory(), 0); !errors.Is(err, ErrMaxInitCodeSizeExceeded) {
				t.Fatalf("default limit error = %v", err)
			}
			evm.Config.ConfigExtensions = &ConfigExtensions{OverrideCodeSizeCheck: true}
			if _, err := test.gas(evm, nil, stack, NewMemory(), 0); err != nil {
				t.Fatalf("override rejected: %v", err)
			}
		})
	}
}

func TestMedusaRuntimeCodeSizeOverride(t *testing.T) {
	for _, amsterdam := range []bool{false, true} {
		for _, override := range []bool{false, true} {
			db, _ := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
			base := amsterdam8037EVM(db)
			cfg := *params.MergedTestChainConfig
			size := params.MaxCodeSize + 1
			if amsterdam {
				cfg.AmsterdamTime = new(uint64)
				size = params.MaxCodeSizeAmsterdam + 1
			}
			config := Config{}
			if override {
				config.ConfigExtensions = &ConfigExtensions{OverrideCodeSizeCheck: true}
			}
			evm := NewEVM(base.Context, db, &cfg, config)
			code := []byte{byte(PUSH3), byte(size >> 16), byte(size >> 8), byte(size), byte(PUSH0), byte(RETURN)}
			ret, _, _, err := evm.Create(common.Address{1}, code, NewGasBudget(1_000_000_000, 1_000_000_000), new(uint256.Int))
			if override {
				if err != nil || len(ret) != size {
					t.Fatalf("amsterdam=%v override failed: len=%d err=%v", amsterdam, len(ret), err)
				}
			} else if !errors.Is(err, ErrMaxCodeSizeExceeded) {
				t.Fatalf("amsterdam=%v default limit error = %v", amsterdam, err)
			}
		}
	}
}

type medusaTestPrecompile struct{}

func (medusaTestPrecompile) RequiredGas([]byte) uint64 { return 1 }
func (medusaTestPrecompile) Run(input []byte) ([]byte, error) {
	return append([]byte("custom:"), input...), nil
}
func (medusaTestPrecompile) Name() string { return "medusa-test" }

func TestMedusaPrecompileAndAddressOverrides(t *testing.T) {
	db, _ := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
	evm := amsterdam8037EVM(db)
	precompileAddr, deployAddr := common.Address{1}, common.Address{2}
	code := []byte{byte(STOP)}
	evm.Config.ConfigExtensions = &ConfigExtensions{
		AdditionalPrecompiles:    map[common.Address]PrecompiledContract{precompileAddr: medusaTestPrecompile{}},
		ContractAddressOverrides: map[common.Hash]common.Address{crypto.Keccak256Hash(code): deployAddr},
	}
	ret, _, err := evm.Call(common.Address{}, precompileAddr, []byte("input"), NewGasBudget(1_000_000, 1_000_000), new(uint256.Int))
	if err != nil || !bytes.Equal(ret, []byte("custom:input")) {
		t.Fatalf("precompile result %q err=%v", ret, err)
	}
	_, addr, _, err := evm.Create(common.Address{}, code, NewGasBudget(1_000_000, 1_000_000), new(uint256.Int))
	if err != nil || addr != deployAddr {
		t.Fatalf("override deployment addr=%s err=%v", addr, err)
	}
	_, addr, _, err = evm.Create(common.Address{}, code, NewGasBudget(1_000_000, 1_000_000), new(uint256.Int))
	if err != nil || addr == deployAddr {
		t.Fatalf("override should be consumed: addr=%s err=%v", addr, err)
	}
	contract := NewContract(common.Address{}, common.Address{}, new(uint256.Int), NewGasBudget(0, 0), nil)
	contract.SetCaller(precompileAddr)
	if contract.Caller() != precompileAddr {
		t.Fatal("caller override lost")
	}
}
