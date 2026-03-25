package main

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
)

// TxInput represents a single input (vin) in a transaction
type TxInput struct {
	Txid      string
	Vout      uint32
	ScriptSig []byte
	Sequence  uint32
	Witness   [][]byte // Only populated if SegWit
}

// TxOutput represents a single output (vout) in a transaction
type TxOutput struct {
	Value        uint64
	ScriptPubKey []byte
}

// Transaction represents the fully parsed raw transaction
type Transaction struct {
	Version  int32
	IsSegwit bool
	Inputs   []TxInput
	Outputs  []TxOutput
	Locktime uint32

	// Raw byte metrics needed for the final JSON
	Size         int
	WitnessBytes int
}

// ByteReader helps us read sequentially through the raw transaction bytes
type ByteReader struct {
	data   []byte
	cursor int
}

func NewByteReader(data []byte) *ByteReader {
	return &ByteReader{data: data, cursor: 0}
}

// ReadBytes reads 'n' bytes, allocating a NEW slice to prevent mutation bugs
func (br *ByteReader) ReadBytes(n int) ([]byte, error) {
	if br.cursor+n > len(br.data) {
		return nil, fmt.Errorf("unexpected end of data")
	}
	res := make([]byte, n)
	copy(res, br.data[br.cursor:br.cursor+n])
	br.cursor += n
	return res, nil
}

// ReadInt32LE reads 4 bytes as a Little-Endian signed integer
func (br *ByteReader) ReadInt32LE() (int32, error) {
	b, err := br.ReadBytes(4)
	if err != nil {
		return 0, err
	}
	return int32(binary.LittleEndian.Uint32(b)), nil
}

// ReadUint32LE reads 4 bytes as a Little-Endian unsigned integer
func (br *ByteReader) ReadUint32LE() (uint32, error) {
	b, err := br.ReadBytes(4)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(b), nil
}

// ReadUint64LE reads 8 bytes as a Little-Endian unsigned integer (used for Satoshi values)
func (br *ByteReader) ReadUint64LE() (uint64, error) {
	b, err := br.ReadBytes(8)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint64(b), nil
}

// ReadVarInt reads a Bitcoin variable length integer
func (br *ByteReader) ReadVarInt() (uint64, error) {
	b, err := br.ReadBytes(1)
	if err != nil {
		return 0, err
	}

	prefix := b[0]
	if prefix < 0xfd {
		return uint64(prefix), nil
	} else if prefix == 0xfd {
		val, err := br.ReadBytes(2)
		if err != nil {
			return 0, err
		}
		return uint64(binary.LittleEndian.Uint16(val)), nil
	} else if prefix == 0xfe {
		val, err := br.ReadBytes(4)
		if err != nil {
			return 0, err
		}
		return uint64(binary.LittleEndian.Uint32(val)), nil
	} else {
		val, err := br.ReadBytes(8)
		if err != nil {
			return 0, err
		}
		return binary.LittleEndian.Uint64(val), nil
	}
}

// ReverseBytes is a utility to flip Little-Endian arrays to Big-Endian for display
func ReverseBytes(b []byte) []byte {
	res := make([]byte, len(b))
	for i := 0; i < len(b); i++ {
		res[i] = b[len(b)-1-i]
	}
	return res
}

// ParseTx keeps Phase 1 (Single Transaction Mode) working perfectly
func ParseTx(hexStr string) (*Transaction, error) {
	rawBytes, err := hex.DecodeString(hexStr)
	if err != nil {
		return nil, fmt.Errorf("invalid hex: %v", err)
	}
	br := NewByteReader(rawBytes)

	tx, err := ParseTxFromReader(br)
	if err != nil {
		return nil, err
	}

	// Phase 1 specific check: ensuring no trailing garbage in the single string
	if br.cursor != len(rawBytes) {
		return nil, fmt.Errorf("trailing garbage bytes detected: parsed %d out of %d bytes", br.cursor, len(rawBytes))
	}

	return tx, nil
}

// ParseTxFromReader is the core engine used by both Phase 1 and Phase 2
func ParseTxFromReader(br *ByteReader) (*Transaction, error) {
	// Record exactly where we started in the massive block buffer
	startCursor := br.cursor

	tx := &Transaction{}

	// Step A: Version
	var err error
	tx.Version, err = br.ReadInt32LE()
	if err != nil {
		return nil, err
	}

	// Step B & C: SegWit Trap & Input Count
	inCount, err := br.ReadVarInt()
	if err != nil {
		return nil, err
	}

	if inCount == 0 {
		tx.IsSegwit = true

		flag, err := br.ReadBytes(1)
		if err != nil || flag[0] != 0x01 {
			return nil, fmt.Errorf("invalid segwit flag")
		}

		tx.WitnessBytes += 2 // Marker and Flag

		inCount, err = br.ReadVarInt()
		if err != nil {
			return nil, err
		}
	}

	// Step D: Parse Inputs
	for i := uint64(0); i < inCount; i++ {
		var input TxInput

		txidBytes, err := br.ReadBytes(32)
		if err != nil {
			return nil, err
		}
		input.Txid = hex.EncodeToString(ReverseBytes(txidBytes))

		input.Vout, err = br.ReadUint32LE()
		if err != nil {
			return nil, err
		}

		scriptLen, err := br.ReadVarInt()
		if err != nil {
			return nil, err
		}

		input.ScriptSig, err = br.ReadBytes(int(scriptLen))
		if err != nil {
			return nil, err
		}

		input.Sequence, err = br.ReadUint32LE()
		if err != nil {
			return nil, err
		}

		tx.Inputs = append(tx.Inputs, input)
	}

	// Step E: Parse Outputs
	outCount, err := br.ReadVarInt()
	if err != nil {
		return nil, err
	}

	for i := uint64(0); i < outCount; i++ {
		var output TxOutput

		output.Value, err = br.ReadUint64LE()
		if err != nil {
			return nil, err
		}

		scriptLen, err := br.ReadVarInt()
		if err != nil {
			return nil, err
		}

		output.ScriptPubKey, err = br.ReadBytes(int(scriptLen))
		if err != nil {
			return nil, err
		}

		tx.Outputs = append(tx.Outputs, output)
	}

	// Step F: Parse Witness Data
	if tx.IsSegwit {
		witnessStartCursor := br.cursor

		for i := 0; i < len(tx.Inputs); i++ {
			itemCount, err := br.ReadVarInt()
			if err != nil {
				return nil, err
			}

			for j := uint64(0); j < itemCount; j++ {
				itemLen, err := br.ReadVarInt()
				if err != nil {
					return nil, err
				}

				itemBytes, err := br.ReadBytes(int(itemLen))
				if err != nil {
					return nil, err
				}

				tx.Inputs[i].Witness = append(tx.Inputs[i].Witness, itemBytes)
			}
		}

		witnessEndCursor := br.cursor
		tx.WitnessBytes += (witnessEndCursor - witnessStartCursor)
	}

	// Step G: Locktime
	tx.Locktime, err = br.ReadUint32LE()
	if err != nil {
		return nil, err
	}

	// Calculate the exact size based on how far the cursor moved!
	tx.Size = br.cursor - startCursor

	return tx, nil
}
