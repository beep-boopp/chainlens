package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
)

// DoubleSHA256 performs the standard Bitcoin hash (SHA256(SHA256(data)))
func DoubleSHA256(b []byte) []byte {
	h1 := sha256.Sum256(b)
	h2 := sha256.Sum256(h1[:])
	return h2[:]
}

// WriteVarInt is the reverse of ReadVarInt, needed to reconstruct the byte array
func WriteVarInt(val uint64) []byte {
	if val < 0xfd {
		return []byte{byte(val)}
	} else if val <= 0xffff {
		b := make([]byte, 3)
		b[0] = 0xfd
		binary.LittleEndian.PutUint16(b[1:], uint16(val))
		return b
	} else if val <= 0xffffffff {
		b := make([]byte, 5)
		b[0] = 0xfe
		binary.LittleEndian.PutUint32(b[1:], uint32(val))
		return b
	} else {
		b := make([]byte, 9)
		b[0] = 0xff
		binary.LittleEndian.PutUint64(b[1:], val)
		return b
	}
}

// ComputeTxid reconstructs the transaction without witness data and hashes it
func (tx *Transaction) ComputeTxid() string {
	var b []byte

	// 1. Version
	ver := make([]byte, 4)
	binary.LittleEndian.PutUint32(ver, uint32(tx.Version))
	b = append(b, ver...)

	// 2. Input Count
	b = append(b, WriteVarInt(uint64(len(tx.Inputs)))...)

	// 3. Inputs
	for _, in := range tx.Inputs {
		txidBytes, _ := hex.DecodeString(in.Txid)
		b = append(b, ReverseBytes(txidBytes)...) // Must reverse back to Little-Endian for hashing

		vout := make([]byte, 4)
		binary.LittleEndian.PutUint32(vout, in.Vout)
		b = append(b, vout...)

		b = append(b, WriteVarInt(uint64(len(in.ScriptSig)))...)
		b = append(b, in.ScriptSig...)

		seq := make([]byte, 4)
		binary.LittleEndian.PutUint32(seq, in.Sequence)
		b = append(b, seq...)
	}

	// 4. Output Count
	b = append(b, WriteVarInt(uint64(len(tx.Outputs)))...)

	// 5. Outputs
	for _, out := range tx.Outputs {
		val := make([]byte, 8)
		binary.LittleEndian.PutUint64(val, out.Value)
		b = append(b, val...)

		b = append(b, WriteVarInt(uint64(len(out.ScriptPubKey)))...)
		b = append(b, out.ScriptPubKey...)
	}

	// 6. Locktime
	lt := make([]byte, 4)
	binary.LittleEndian.PutUint32(lt, tx.Locktime)
	b = append(b, lt...)

	// Hash the reconstructed bytes and reverse it for the final string display
	hash := DoubleSHA256(b)
	return hex.EncodeToString(ReverseBytes(hash))
}
