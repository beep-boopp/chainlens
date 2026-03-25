//go:build web

package main

// web.go — HTTP server for the Chain Lens web visualizer.
//
// The //go:build web constraint above prevents this file from being compiled
// during a normal `go run .` or `go build .` (the CLI build). It is only
// included when the "web" build tag is set explicitly:
//
//   go run -tags web web.go parser.go script.go address.go hash.go report.go block.go undo.go
//
// Fixture and Prevout are re-declared here (identical to main.go) because
// main.go is excluded from this compilation to avoid a duplicate main().

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
)

// --------------------------------------------------------------------------
// Types re-declared from main.go (excluded from this build)
// --------------------------------------------------------------------------

// Prevout represents a spent output supplied by the fixture.
type Prevout struct {
	Txid            string `json:"txid"`
	Vout            uint32 `json:"vout"`
	ValueSats       uint64 `json:"value_sats"`
	ScriptPubkeyHex string `json:"script_pubkey_hex"`
}

// Fixture is the JSON structure consumed by both the CLI and web API.
type Fixture struct {
	Network  string    `json:"network"`
	RawTx    string    `json:"raw_tx"`
	Prevouts []Prevout `json:"prevouts"`
}

// --------------------------------------------------------------------------
// Entry point
// --------------------------------------------------------------------------

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "3000"
	}

	// Required by spec: print exactly one line with the URL before serving.
	fmt.Printf("http://127.0.0.1:%s\n", port)

	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", handleHealth)
	mux.HandleFunc("/api/analyze", handleAnalyze)
	mux.HandleFunc("/api/analyze-block", handleAnalyzeBlock)

	// Serve the ui/ directory for all other paths.
	mux.Handle("/", http.FileServer(http.Dir("ui")))

	if err := http.ListenAndServe(":"+port, mux); err != nil {
		fmt.Fprintf(os.Stderr, "server error: %v\n", err)
		os.Exit(1)
	}
}

// --------------------------------------------------------------------------
// Helpers
// --------------------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.Encode(v) //nolint:errcheck
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"ok": false,
		"error": map[string]string{
			"code":    code,
			"message": message,
		},
	})
}

// --------------------------------------------------------------------------
// Handlers
// --------------------------------------------------------------------------

func handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func handleAnalyze(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST required")
		return
	}

	var fixture Fixture
	if err := json.NewDecoder(r.Body).Decode(&fixture); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_FIXTURE", err.Error())
		return
	}

	report, err := analyzeFixture(fixture)
	if err != nil {
		writeError(w, http.StatusBadRequest, "ANALYSIS_ERROR", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, report)
}

func handleAnalyzeBlock(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "POST required")
		return
	}

	// Accept up to 512 MB (raw block files can be large).
	if err := r.ParseMultipartForm(512 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_FORM", err.Error())
		return
	}

	tmpDir, err := os.MkdirTemp("", "chainlens-block-*")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "TEMP_DIR_ERROR", err.Error())
		return
	}
	defer os.RemoveAll(tmpDir)

	// saveField reads an uploaded file field and writes it to a temp path.
	saveField := func(field string) (string, error) {
		f, _, ferr := r.FormFile(field)
		if ferr != nil {
			return "", fmt.Errorf("missing field %q: %v", field, ferr)
		}
		defer f.Close()
		dest := filepath.Join(tmpDir, field)
		out, ferr := os.Create(dest)
		if ferr != nil {
			return "", ferr
		}
		defer out.Close()
		if _, ferr = io.Copy(out, f); ferr != nil {
			return "", ferr
		}
		return dest, nil
	}

	blkPath, err := saveField("blk")
	if err != nil {
		writeError(w, http.StatusBadRequest, "MISSING_BLK", err.Error())
		return
	}
	revPath, err := saveField("rev")
	if err != nil {
		writeError(w, http.StatusBadRequest, "MISSING_REV", err.Error())
		return
	}
	xorPath, err := saveField("xor")
	if err != nil {
		writeError(w, http.StatusBadRequest, "MISSING_XOR", err.Error())
		return
	}

	report, err := analyzeBlock(blkPath, revPath, xorPath)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BLOCK_ANALYSIS_ERROR", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, report)
}

// --------------------------------------------------------------------------
// Transaction analysis
// --------------------------------------------------------------------------

// analyzeFixture parses a transaction fixture and returns a complete TxReport.
// It replicates the logic in main.go and WriteReport (report.go) without
// any file-I/O side effects so it can be used from the HTTP handler.
func analyzeFixture(fixture Fixture) (*TxReport, error) {
	tx, err := ParseTx(fixture.RawTx)
	if err != nil {
		return nil, fmt.Errorf("parse error: %v", err)
	}

	// Sum outputs.
	var totalOutputSats uint64
	for _, out := range tx.Outputs {
		totalOutputSats += out.Value
	}

	// Match prevouts to inputs.
	var totalInputSats uint64
	for _, in := range tx.Inputs {
		found := false
		for _, p := range fixture.Prevouts {
			if in.Txid == p.Txid && in.Vout == p.Vout {
				totalInputSats += p.ValueSats
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("missing prevout for input %s:%d", in.Txid, in.Vout)
		}
	}

	feeSats := totalInputSats - totalOutputSats
	txid := tx.ComputeTxid()

	var wtxid *string
	if tx.IsSegwit {
		rawBytes, _ := hex.DecodeString(fixture.RawTx)
		h := DoubleSHA256(rawBytes)
		s := hex.EncodeToString(ReverseBytes(h))
		wtxid = &s
	}

	baseSize := tx.Size - tx.WitnessBytes
	weight := (baseSize * 4) + tx.WitnessBytes
	vbytes := (weight + 3) / 4

	report := &TxReport{
		Ok:              true,
		Network:         fixture.Network,
		Segwit:          tx.IsSegwit,
		Txid:            txid,
		Wtxid:           wtxid,
		Version:         tx.Version,
		Locktime:        tx.Locktime,
		SizeBytes:       tx.Size,
		Weight:          weight,
		Vbytes:          vbytes,
		TotalInputSats:  totalInputSats,
		TotalOutputSats: totalOutputSats,
		FeeSats:         feeSats,
		FeeRateSatVb:    math.Round(float64(feeSats)/float64(vbytes)*100) / 100,
		Warnings:        []WarningReport{},
	}

	// Locktime classification.
	if tx.Locktime == 0 {
		report.LocktimeType = "none"
	} else if tx.Locktime < 500_000_000 {
		report.LocktimeType = "block_height"
		report.LocktimeValue = tx.Locktime
	} else {
		report.LocktimeType = "unix_timestamp"
		report.LocktimeValue = tx.Locktime
	}

	// SegWit savings.
	if tx.IsSegwit {
		legacyWeight := tx.Size * 4
		savings := float64(legacyWeight-weight) / float64(legacyWeight) * 100
		report.SegwitSavings = &SegwitSavings{
			WitnessBytes:    tx.WitnessBytes,
			NonWitnessBytes: baseSize,
			TotalBytes:      tx.Size,
			WeightActual:    weight,
			WeightIfLegacy:  legacyWeight,
			SavingsPct:      math.Round(savings*100) / 100,
		}
	}

	// Inputs.
	report.RbfSignaling = false
	for _, in := range tx.Inputs {
		if in.Sequence < 0xfffffffe {
			report.RbfSignaling = true
		}

		var match Prevout
		for _, p := range fixture.Prevouts {
			if p.Txid == in.Txid && p.Vout == in.Vout {
				match = p
				break
			}
		}

		prevScript, _ := hex.DecodeString(match.ScriptPubkeyHex)
		sType := ClassifyInputScript(in.ScriptSig, in.Witness, prevScript)
		addr := DeriveAddress(ClassifyOutputScript(prevScript), prevScript)

		witHex := []string{}
		for _, w := range in.Witness {
			witHex = append(witHex, hex.EncodeToString(w))
		}

		rtl := RelTimelockReport{Enabled: (in.Sequence & 0x80000000) == 0}
		if rtl.Enabled {
			seqVal := in.Sequence & 0x0000FFFF
			if (in.Sequence & (1 << 22)) != 0 {
				rtl.Type = "time"
				rtl.Value = seqVal * 512
			} else {
				rtl.Type = "blocks"
				rtl.Value = seqVal
			}
		}

		vin := VinReport{
			Txid:         in.Txid,
			Vout:         in.Vout,
			Sequence:     in.Sequence,
			ScriptSigHex: hex.EncodeToString(in.ScriptSig),
			ScriptAsm:    ScriptToAsm(in.ScriptSig),
			Witness:      witHex,
			ScriptType:   sType,
			Address:      addr,
			Prevout: PrevoutReport{
				ValueSats:       match.ValueSats,
				ScriptPubkeyHex: match.ScriptPubkeyHex,
			},
			RelativeTimelock: rtl,
		}
		if (sType == "p2wsh" || sType == "p2sh-p2wsh") && len(in.Witness) > 0 {
			vin.WitnessScriptAsm = ScriptToAsm(in.Witness[len(in.Witness)-1])
		}
		report.Vin = append(report.Vin, vin)
	}

	// Outputs.
	for i, out := range tx.Outputs {
		sType := ClassifyOutputScript(out.ScriptPubKey)
		addr := DeriveAddress(sType, out.ScriptPubKey)

		if out.Value < 546 && sType != "op_return" {
			report.Warnings = append(report.Warnings, WarningReport{Code: "DUST_OUTPUT"})
		}
		if sType == "unknown" {
			report.Warnings = append(report.Warnings, WarningReport{Code: "UNKNOWN_OUTPUT_SCRIPT"})
		}

		vout := VoutReport{
			N:               uint32(i),
			ValueSats:       out.Value,
			ScriptPubkeyHex: hex.EncodeToString(out.ScriptPubKey),
			ScriptAsm:       ScriptToAsm(out.ScriptPubKey),
			ScriptType:      sType,
			Address:         addr,
		}
		if sType == "op_return" {
			opData := ParseOpReturn(out.ScriptPubKey)
			vout.OpReturnDataHex = opData.Hex
			vout.OpReturnDataUTF8 = opData.UTF8
			vout.OpReturnProtocol = opData.Protocol
		}
		report.Vout = append(report.Vout, vout)
	}

	if feeSats > 1_000_000 || report.FeeRateSatVb > 200 {
		report.Warnings = append(report.Warnings, WarningReport{Code: "HIGH_FEE"})
	}
	if report.RbfSignaling {
		report.Warnings = append(report.Warnings, WarningReport{Code: "RBF_SIGNALING"})
	}

	return report, nil
}

// --------------------------------------------------------------------------
// Block analysis
// --------------------------------------------------------------------------

// analyzeBlock runs block-mode analysis and returns a BlockReport.
// It mirrors the logic in WriteBlockReport (report.go) but returns the struct
// instead of writing to disk, so it can be used from the HTTP handler.
func analyzeBlock(blkPath, revPath, xorPath string) (*BlockReport, error) {
	rawBlockBytes, err := ExtractFirstBlock(blkPath, xorPath)
	if err != nil {
		return nil, err
	}

	header, reader, err := ParseBlock(rawBlockBytes)
	if err != nil {
		return nil, err
	}

	var transactions []*Transaction
	for i := uint64(0); i < header.TxCount; i++ {
		tx, terr := ParseTxFromReader(reader)
		if terr != nil {
			return nil, fmt.Errorf("failed parsing tx %d: %v", i, terr)
		}
		transactions = append(transactions, tx)
	}

	undoData, _ := ExtractUndoData(revPath, xorPath)
	return buildBlockReport(header, transactions, undoData), nil
}

// buildBlockReport assembles a BlockReport from parsed block data.
// This mirrors WriteBlockReport in report.go but returns *BlockReport.
func buildBlockReport(header *BlockHeader, transactions []*Transaction, undoData []byte) *BlockReport {
	var txReports []TxReport
	var totalWeight int
	scriptCounts := make(map[string]int)

	for _, tx := range transactions {
		txReports = append(txReports, BuildBlockTxReport(tx))

		baseSize := tx.Size - tx.WitnessBytes
		w := (baseSize * 4) + tx.WitnessBytes
		totalWeight += w

		for _, out := range tx.Outputs {
			sType := ClassifyOutputScript(out.ScriptPubKey)
			scriptCounts[sType]++
		}
	}

	// Patch prevout data from undo records.
	var totalFees uint64
	if len(undoData) > 0 {
		allCoins := safeParseUndoRecords(undoData)
		for i := 1; i < len(txReports) && i-1 < len(allCoins); i++ {
			tx := transactions[i]
			coins := allCoins[i-1]
			var totalIn uint64
			for j, coin := range coins {
				if j >= len(txReports[i].Vin) {
					break
				}
				txReports[i].Vin[j].Prevout.ValueSats = coin.Amount
				txReports[i].Vin[j].Prevout.ScriptPubkeyHex = hex.EncodeToString(coin.ScriptPubKey)
				sType := ClassifyInputScript(tx.Inputs[j].ScriptSig, tx.Inputs[j].Witness, coin.ScriptPubKey)
				txReports[i].Vin[j].ScriptType = sType
				txReports[i].Vin[j].Address = DeriveAddress(ClassifyOutputScript(coin.ScriptPubKey), coin.ScriptPubKey)
				if (sType == "p2wsh" || sType == "p2sh-p2wsh") && len(tx.Inputs[j].Witness) > 0 {
					wit := tx.Inputs[j].Witness
					txReports[i].Vin[j].WitnessScriptAsm = ScriptToAsm(wit[len(wit)-1])
				}
				totalIn += coin.Amount
			}
			var fee uint64
			if totalIn >= txReports[i].TotalOutputSats {
				fee = totalIn - txReports[i].TotalOutputSats
			}
			txReports[i].TotalInputSats = totalIn
			txReports[i].FeeSats = fee
			if txReports[i].Vbytes > 0 {
				txReports[i].FeeRateSatVb = math.Round(float64(fee)/float64(txReports[i].Vbytes)*100) / 100
			}
			totalFees += fee
		}
	}

	// Coinbase transaction (index 0).
	cbTx := transactions[0]
	var cbTotalOut uint64
	for _, out := range cbTx.Outputs {
		cbTotalOut += out.Value
	}

	// Decode BIP34 block height from coinbase scriptSig.
	var height uint32
	cbScript := cbTx.Inputs[0].ScriptSig
	if len(cbScript) > 0 {
		pushLen := int(cbScript[0])
		if pushLen > 0 && 1+pushLen <= len(cbScript) {
			padded := make([]byte, 4)
			copy(padded, cbScript[1:1+pushLen])
			height = binary.LittleEndian.Uint32(padded)
		}
	}

	// Derive authoritative block-level total fees from the coinbase output.
	// fees = coinbase_total_output − block_subsidy (correct regardless of undo data quality).
	halvings := uint64(height) / 210_000
	var blockSubsidy uint64
	if halvings < 64 {
		blockSubsidy = 5_000_000_000 >> halvings
	}
	if cbTotalOut > blockSubsidy {
		totalFees = cbTotalOut - blockSubsidy
	}

	var avgFeeRate float64
	if totalWeight > 0 && totalFees > 0 {
		totalVbytes := (totalWeight + 3) / 4
		avgFeeRate = math.Round(float64(totalFees)/float64(totalVbytes)*100) / 100
	}

	// Verify Merkle root.
	txids := make([]string, len(txReports))
	for i, r := range txReports {
		txids[i] = r.Txid
	}
	merkleRootValid := ComputeMerkleRoot(txids) == header.MerkleRoot

	return &BlockReport{
		Ok:   true,
		Mode: "block",
		BlockHeader: BlockHeaderReport{
			Version:         header.Version,
			PrevBlockHash:   header.PreviousBlockHash,
			MerkleRoot:      header.MerkleRoot,
			MerkleRootValid: merkleRootValid,
			Timestamp:       header.Timestamp,
			Bits:            header.Bits,
			Nonce:           header.Nonce,
			BlockHash:       header.BlockHash,
		},
		TxCount: header.TxCount,
		Coinbase: CoinbaseReport{
			Bip34Height:       height,
			CoinbaseScriptHex: hex.EncodeToString(cbScript),
			TotalOutputSats:   cbTotalOut,
		},
		Transactions: txReports,
		BlockStats: BlockStatsReport{
			TotalFeesSats:     totalFees,
			TotalWeight:       totalWeight,
			AvgFeeRateSatVb:   avgFeeRate,
			ScriptTypeSummary: scriptCounts,
		},
	}
}
