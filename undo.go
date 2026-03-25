package main

import (
	"encoding/binary"
	"math/big"
)

type UndoCoin struct {
	Amount       uint64
	ScriptPubKey []byte
}

// 1. Bitcoin Core's custom Base-128 VarInt Reader
func ReadBase128VarInt(data []byte, cursor *int) uint64 {
	var n uint64 = 0
	for {
		b := data[*cursor]
		*cursor++
		n = (n << 7) | uint64(b&0x7F)
		if (b & 0x80) != 0 {
			n++
		} else {
			return n
		}
	}
}

// 2. Standard CompactSize for reading vector lengths
func ReadCompactSize(data []byte, cursor *int) uint64 {
	b := data[*cursor]
	*cursor++
	if b < 0xfd {
		return uint64(b)
	} else if b == 0xfd {
		v := binary.LittleEndian.Uint16(data[*cursor:])
		*cursor += 2
		return uint64(v)
	} else if b == 0xfe {
		v := binary.LittleEndian.Uint32(data[*cursor:])
		*cursor += 4
		return uint64(v)
	}
	v := binary.LittleEndian.Uint64(data[*cursor:])
	*cursor += 8
	return v
}

// 3. Decompress the Satoshi Amount
func DecompressAmount(x uint64) uint64 {
	if x == 0 {
		return 0
	}
	x--
	e := x % 10
	x /= 10
	var n uint64
	if e < 9 {
		d := (x % 9) + 1
		x /= 9
		n = x*10 + d
	} else {
		n = x + 1
	}
	for i := uint64(0); i < e; i++ {
		n *= 10
	}
	return n
}

// 4. Decompress the ScriptPubKey
func DecompressScript(sizeCode uint64, data []byte) []byte {
	switch sizeCode {
	case 0x00: // P2PKH: OP_DUP OP_HASH160 <20-byte> OP_EQUALVERIFY OP_CHECKSIG
		return append(append([]byte{0x76, 0xa9, 0x14}, data...), 0x88, 0xac)
	case 0x01: // P2SH: OP_HASH160 <20-byte> OP_EQUAL
		return append(append([]byte{0xa9, 0x14}, data...), 0x87)
	case 0x02, 0x03: // P2PK Compressed
		return append(append([]byte{33, byte(sizeCode)}, data...), 0xac)
	case 0x04, 0x05: // P2PK Uncompressed: Reconstruct Y from X!
		// X^3 + 7
		x := new(big.Int).SetBytes(data)
		p, _ := new(big.Int).SetString("FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFEFFFFFC2F", 16)
		x3 := new(big.Int).Exp(x, big.NewInt(3), p)
		ySq := new(big.Int).Add(x3, big.NewInt(7))
		ySq.Mod(ySq, p)

		// Calculate the modular square root: Y = (X^3 + 7)^((P+1)/4) mod P
		exp := new(big.Int).Add(p, big.NewInt(1))
		exp.Div(exp, big.NewInt(4))
		y := new(big.Int).Exp(ySq, exp, p)

		isYEven := y.Bit(0) == 0
		wantEven := sizeCode == 0x04
		if isYEven != wantEven {
			y.Sub(p, y)
		}

		yBytes := y.Bytes()
		paddedY := make([]byte, 32)
		copy(paddedY[32-len(yBytes):], yBytes)

		script := append([]byte{0x41, 0x04}, data...)
		script = append(script, paddedY...)
		script = append(script, 0xac)
		return script
	}
	// If sizeCode >= 6, the script was just stored uncompressed.
	return data
}

// 5. The Master Parser
func ParseUndoRecords(undoData []byte) [][]UndoCoin {
	cursor := 0
	dataLen := len(undoData)

	if cursor >= dataLen {
		return nil
	}
	txUndoCount := ReadCompactSize(undoData, &cursor)

	var allCoins [][]UndoCoin

	// Note: CTxUndo array skips the Coinbase transaction!
	for i := uint64(0); i < txUndoCount; i++ {
		if cursor >= dataLen {

			break
		}
		inCount := ReadCompactSize(undoData, &cursor)

		var txCoins []UndoCoin
		broken := false

		for j := uint64(0); j < inCount; j++ {
			// nCode (Height + Coinbase flag)
			if cursor >= dataLen {
				broken = true
				break
			}
			_ = ReadBase128VarInt(undoData, &cursor)

			// Compressed Amount
			if cursor >= dataLen {
				broken = true
				break
			}
			compAmt := ReadBase128VarInt(undoData, &cursor)
			sats := DecompressAmount(compAmt)

			// Compressed Script Size
			if cursor >= dataLen {
				broken = true
				break
			}
			scriptSizeCode := ReadBase128VarInt(undoData, &cursor)

			var scriptLen uint64
			if scriptSizeCode == 0 || scriptSizeCode == 1 {
				scriptLen = 20
			} else if scriptSizeCode >= 2 && scriptSizeCode <= 5 {
				scriptLen = 32
			} else {
				scriptLen = scriptSizeCode - 6
			}

			if scriptLen > uint64(dataLen) || cursor+int(scriptLen) > dataLen {

				broken = true
				break
			}
			scriptData := undoData[cursor : cursor+int(scriptLen)]
			cursor += int(scriptLen)

			txCoins = append(txCoins, UndoCoin{
				Amount:       sats,
				ScriptPubKey: DecompressScript(scriptSizeCode, scriptData),
			})
		}
		allCoins = append(allCoins, txCoins)
		if broken {
			break
		}
	}
	return allCoins
}
