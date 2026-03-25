package main

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"strings"
)

// ExtractFirstBlock reads the file, decompresses if needed, applies XOR, and isolates the first block
func ExtractFirstBlock(blkPath string, xorPath string) ([]byte, error) {
	// 1. Read the 8-byte XOR key
	key, err := os.ReadFile(xorPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read xor.dat: %v", err)
	}

	// 2. Open the block file
	file, err := os.Open(blkPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open blk file: %v", err)
	}
	defer file.Close()

	// 3. Decompress the file if it ends in .gz
	var rawBlk []byte
	if strings.HasSuffix(blkPath, ".gz") {
		gz, err := gzip.NewReader(file)
		if err != nil {
			return nil, fmt.Errorf("failed to create gzip reader: %v", err)
		}
		defer gz.Close()
		rawBlk, err = io.ReadAll(gz)
		if err != nil {
			return nil, fmt.Errorf("failed to read gzipped file: %v", err)
		}
	} else {
		rawBlk, err = io.ReadAll(file)
		if err != nil {
			return nil, fmt.Errorf("failed to read blk file: %v", err)
		}
	}

	// 4. Apply the XOR bitwise operation to decode the bytes
	decoded := make([]byte, len(rawBlk))
	for i := range rawBlk {
		decoded[i] = rawBlk[i] ^ key[i%8]
	}

	// 5. Find the Mainnet Magic Bytes (f9beb4d9)
	magic := []byte{0xf9, 0xbe, 0xb4, 0xd9}
	idx := bytes.Index(decoded, magic)
	if idx == -1 {
		return nil, fmt.Errorf("mainnet magic bytes not found in decoded data")
	}

	// 6. Read the 4-byte Block Size right after the magic bytes
	sizeBytes := decoded[idx+4 : idx+8]
	blockSize := binary.LittleEndian.Uint32(sizeBytes)

	// 7. Slice out exactly the raw block data (80-byte header + transactions)
	blockStart := idx + 8
	blockEnd := blockStart + int(blockSize)

	if blockEnd > len(decoded) {
		return nil, fmt.Errorf("block size exceeds file length")
	}

	return decoded[blockStart:blockEnd], nil
}

// ExtractUndoData reads the rev*.dat file, XOR-decodes it, and returns the raw undo bytes
// for the first block entry (same magic-bytes + size prefix as blk*.dat).
func ExtractUndoData(revPath string, xorPath string) ([]byte, error) {
	key, err := os.ReadFile(xorPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read xor.dat: %v", err)
	}

	file, err := os.Open(revPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open rev file: %v", err)
	}
	defer file.Close()

	var raw []byte
	if strings.HasSuffix(revPath, ".gz") {
		gz, err := gzip.NewReader(file)
		if err != nil {
			return nil, fmt.Errorf("failed to create gzip reader: %v", err)
		}
		defer gz.Close()
		raw, err = io.ReadAll(gz)
		if err != nil {
			return nil, fmt.Errorf("failed to read gzipped rev file: %v", err)
		}
	} else {
		raw, err = io.ReadAll(file)
		if err != nil {
			return nil, fmt.Errorf("failed to read rev file: %v", err)
		}
	}

	decoded := make([]byte, len(raw))
	for i := range raw {
		decoded[i] = raw[i] ^ key[i%8]
	}

	magic := []byte{0xf9, 0xbe, 0xb4, 0xd9}
	idx := bytes.Index(decoded, magic)
	if idx == -1 {
		return nil, fmt.Errorf("mainnet magic bytes not found in rev file")
	}

	dataSize := binary.LittleEndian.Uint32(decoded[idx+4 : idx+8])
	dataStart := idx + 8
	dataEnd := dataStart + int(dataSize)
	if dataEnd > len(decoded) {
		return nil, fmt.Errorf("undo data size exceeds file length")
	}

	return decoded[dataStart:dataEnd], nil
}

// BlockHeader holds the 80-byte block metadata
type BlockHeader struct {
	BlockHash         string
	Version           int32
	PreviousBlockHash string
	MerkleRoot        string
	Timestamp         uint32
	Bits              string
	Nonce             uint32
	TxCount           uint64
}

// ParseBlock extracts the header and transaction count safely
func ParseBlock(rawBlock []byte) (*BlockHeader, *ByteReader, error) {
	if len(rawBlock) < 80 {
		return nil, nil, fmt.Errorf("block too small to contain header")
	}

	// The block hash is the Double-SHA256 of the first 80 bytes
	headerBytes := rawBlock[:80]
	hashBytes := DoubleSHA256(headerBytes)
	blockHash := hex.EncodeToString(ReverseBytes(hashBytes))

	// Manually slice the bytes to avoid any ByteReader method mismatches!
	header := &BlockHeader{
		BlockHash:         blockHash,
		Version:           int32(binary.LittleEndian.Uint32(rawBlock[0:4])),
		PreviousBlockHash: hex.EncodeToString(ReverseBytes(rawBlock[4:36])),
		MerkleRoot:        hex.EncodeToString(ReverseBytes(rawBlock[36:68])),
		Timestamp:         binary.LittleEndian.Uint32(rawBlock[68:72]),
		Bits:              hex.EncodeToString(ReverseBytes(rawBlock[72:76])),
		Nonce:             binary.LittleEndian.Uint32(rawBlock[76:80]),
	}

	// Start the reader EXACTLY at byte 80 for the transactions
	reader := &ByteReader{cursor: 80, data: rawBlock}

	// Read VarInt (handling the error your compiler warned us about)
	txCount, err := reader.ReadVarInt()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to read tx count: %v", err)
	}
	header.TxCount = txCount

	return header, reader, nil
}

// ComputeMerkleRoot builds the Bitcoin Merkle tree over a list of txids (display-format hex)
// and returns the root in display-format hex, ready to compare with header.MerkleRoot.
func ComputeMerkleRoot(txids []string) string {
	if len(txids) == 0 {
		return ""
	}

	// txids are display-format (reversed). Unreverse each to get internal byte order.
	hashes := make([][]byte, len(txids))
	for i, txid := range txids {
		b, _ := hex.DecodeString(txid)
		hashes[i] = ReverseBytes(b)
	}

	// Iteratively build the tree until one root remains.
	for len(hashes) > 1 {
		// Bitcoin Merkle trees duplicate the last leaf when count is odd.
		if len(hashes)%2 != 0 {
			hashes = append(hashes, hashes[len(hashes)-1])
		}
		next := make([][]byte, len(hashes)/2)
		for i := 0; i < len(hashes); i += 2 {
			combined := make([]byte, 64)
			copy(combined[:32], hashes[i])
			copy(combined[32:], hashes[i+1])
			next[i/2] = DoubleSHA256(combined)
		}
		hashes = next
	}

	// Return in display format (reversed), matching header.MerkleRoot.
	return hex.EncodeToString(ReverseBytes(hashes[0]))
}
