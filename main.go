package main

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
)

// Prevout represents the spent outputs provided in the fixture
type Prevout struct {
	Txid            string `json:"txid"`
	Vout            uint32 `json:"vout"`
	ValueSats       uint64 `json:"value_sats"`
	ScriptPubkeyHex string `json:"script_pubkey_hex"`
}

// Fixture represents the JSON structure of the test files
type Fixture struct {
	Network  string    `json:"network"`
	RawTx    string    `json:"raw_tx"`
	Prevouts []Prevout `json:"prevouts"`
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintf(os.Stderr, "Usage: %s <fixture.json> OR %s --block <blk> <rev> <xor>\n", os.Args[0], os.Args[0])
		os.Exit(1)
	}

	// BLOCK MODE
	if os.Args[1] == "--block" {
		if len(os.Args) < 5 {
			fmt.Fprintf(os.Stderr, `{"ok":false,"error":{"code":"INVALID_ARGS","message":"Block mode requires blk, rev, and xor files"}}`+"\n")
			os.Exit(1)
		}
		blkFile := os.Args[2]
		revFile := os.Args[3]
		xorFile := os.Args[4]

		// Extract our isolated, decoded block!
		rawBlockBytes, err := ExtractFirstBlock(blkFile, xorFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, `{"ok":false,"error":{"code":"BLOCK_DECODE_ERROR","message":"%v"}}`+"\n", err)
			os.Exit(1)
		}

		// Parse the Block Header
		header, reader, err := ParseBlock(rawBlockBytes)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Failed to parse block: %v\n", err)
			os.Exit(1)
		}

		var transactions []*Transaction

		for i := uint64(0); i < header.TxCount; i++ {
			tx, err := ParseTxFromReader(reader)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Failed parsing tx %d: %v\n", i, err)
				os.Exit(1)
			}
			transactions = append(transactions, tx)
		}

		// Extract undo data from rev file for fee calculation
		undoData, err := ExtractUndoData(revFile, xorFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Warning: could not parse undo data: %v\n", err)
			undoData = nil
		}

		WriteBlockReport(header, transactions, undoData)

		os.Exit(0)
	}

	fixturePath := os.Args[1]

	fileBytes, err := os.ReadFile(fixturePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, `{"ok":false,"error":{"code":"FILE_NOT_FOUND","message":"%v"}}`+"\n", err)
		os.Exit(1)
	}

	var fixture Fixture
	if err := json.Unmarshal(fileBytes, &fixture); err != nil {
		fmt.Fprintf(os.Stderr, `{"ok":false,"error":{"code":"INVALID_FIXTURE","message":"%v"}}`+"\n", err)
		os.Exit(1)
	}

	tx, err := ParseTx(fixture.RawTx)
	if err != nil {
		fmt.Fprintf(os.Stderr, `{"ok":false,"error":{"code":"PARSE_ERROR","message":"%v"}}`+"\n", err)
		os.Exit(1)
	}

	// --- NEW LOGIC: MATCH PREVOUTS AND CALCULATE FEES ---

	var totalInputSats uint64
	var totalOutputSats uint64

	// 1. Calculate Total Outputs (Easy, it's already in our parsed tx)
	for _, out := range tx.Outputs {
		totalOutputSats += out.Value
	}

	// 2. Match Prevouts to Inputs (O(N*M) loop, but N and M are small)
	for i, input := range tx.Inputs {
		found := false
		for _, prev := range fixture.Prevouts {
			if input.Txid == prev.Txid && input.Vout == prev.Vout {
				totalInputSats += prev.ValueSats
				found = true
				break
			}
		}

		if !found {
			// The spec demands an error if a prevout is missing
			fmt.Fprintf(os.Stderr, `{"ok":false,"error":{"code":"MISSING_PREVOUT","message":"Missing prevout for input %s:%d"}}`+"\n", input.Txid, input.Vout)
			os.Exit(1)
		}
		_ = i // We will use 'i' later when we attach the prevout data to our final JSON response
	}

	// 3. The golden formula for Bitcoin miners: Fee = Inputs - Outputs
	feeSats := totalInputSats - totalOutputSats

	// --- HASHS & METRICS ---
	txid := tx.ComputeTxid()

	var wtxid *string
	if tx.IsSegwit {
		rawBytes, _ := hex.DecodeString(fixture.RawTx)
		hash := DoubleSHA256(rawBytes)
		w := hex.EncodeToString(ReverseBytes(hash))
		wtxid = &w
	}

	baseSize := tx.Size - tx.WitnessBytes
	weight := (baseSize * 4) + tx.WitnessBytes
	vbytes := (weight + 3) / 4

	// THE FINAL STEP: Generate the JSON and write it to disk
	WriteReport(tx, fixture, txid, wtxid, weight, vbytes, feeSats, totalInputSats, totalOutputSats)
}
