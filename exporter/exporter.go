// Package exporter menulis .xlsx rapi berisi hanya item tercentang, sudah
// di-transformasi: fill-down penuh (kolom A–F), Ref IO terurut abjad dalam
// tiap grup, urutan item = urutan asli file. Bentuk v0.4.0: 1 item = 1 blok
// table terpisah (header item merge A:F bold+fill abu, header transaksi 14
// kolom = urutan IMPORT tanpa Beg/End Balance, baris Saldo Awal tepat di bawah
// header, baris transaksi ter-group, baris Saldo Akhir), semua cell diberi
// border tipis. Tiap blok transaksi jadi Excel Table (ListObject) dgn filter
// sendiri. Transaksi ADZPH / BPBPH dapat dibuang sesuai opsi export.
package exporter

import (
	"bytes"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/ragiljarvis-max/pkm-detail/importer"
	"github.com/xuri/excelize/v2"
)

// argbBlack = warna hitam. excelize otomatis menambah prefix alpha "FF" pada
// string warna, jadi cukup "000000" (akan jadi FF000000). Jangan pakai 8-digit
// karena jadi 9 digit invalid (ditolak parser ketat seperti openpyxl).
const argbBlack = "000000"

// argbGray = warna abu-abu untuk teks petunjuk collapse. Sama seperti
// argbBlack, excelize otomatis menambah prefix alpha "FF" (jadi FF808080).
const argbGray = "808080"

// hintText = teks petunjuk cara memakai tombol +/− grouping (1x per sheet,
// persis di bawah 18 baris preamble, sebelum blok item pertama).
const hintText = "Petunjuk: klik tombol + / − di margin kiri untuk membuka/menutup detail tiap item."

// numFmt = format angka gaya Indonesia: pemisah ribuan TITIK, desimal KOMA,
// tepat 2 angka di belakang koma (123.123.123,22).
//
// Kode format XLSX SELALU ditulis bentuk kanonik (#,##0.00) — Excel yang
// menerjemahkan ke locale pemakai. Prefix [$-421] memaksa locale Indonesia
// sehingga yang tampil tetap 123.123.123,22 walau Excel-nya ber-locale lain.
// Menulis "#.##0,00" mentah SALAH: Excel membacanya sebagai desimal titik +
// pemisah ribuan koma, bukan sebaliknya.
const numFmt = "[$-421]#,##0.00"

var numFmtRev = numFmt

// numFmtInt = format bilangan bulat tanpa desimal (jumlah hari aktif), juga
// gaya Indonesia: 1.234.
const numFmtInt = "[$-421]#,##0"

var numFmtIntRev = numFmtInt

// dateFmt = format tanggal header rekap harian.
const dateFmt = "yyyy-mm-dd"

var dateFmtRev = dateFmt

// noDateKey = kunci kelompok untuk transaksi yang tanggalnya tak terbaca.
const noDateKey = "(tanpa tanggal)"

// txCols = mapping kolom export → indeks di array 16 sel Trans.Cells.
// URUTAN PERSIS seperti importer.Columns (urutan IMPORT), TAPI TANPA
// "Beg. Balance" (idx 6) dan "End Balance" (idx 12). Hasilnya 14 kolom.
// Label header tiap kolom diambil dari importer.Columns[idx].
var txCols = []int{0, 1, 2, 3, 4, 5, 7, 8, 9, 10, 11, 13, 14, 15}

// recvPos / retPos = posisi kolom tambahan di tata letak blok transaksi.
// Keduanya disisipkan tepat SESUDAH "Qty Issuing" (posisi 8 di txCols) supaya
// pasangan keluar/masuk berdampingan:
//
//	kolom 8 = Qty Issuing, 9 = Receiving, 10 = Return
//
// Receiving hanya ada bila transaksi BPBPH TIDAK dibuang (Options.ExcludeBPBPH
// == false); Return hanya ada bila ADZPH TIDAK dibuang.
const (
	recvPos = 9
	retPos  = 10
)

// recvLabel / retLabel = judul kolom tambahan penerimaan.
const (
	recvLabel = "Receiving"
	retLabel  = "Return"
)

// recvOn true bila kolom Receiving dipasang (BPBPH diikutkan).
func recvOn(opts Options) bool { return !opts.ExcludeBPBPH }

// retOn true bila kolom Return dipasang (ADZPH diikutkan).
func retOn(opts Options) bool { return !opts.ExcludeADZPH }

// blockWidth = jumlah kolom satu blok transaksi: 14 dasar, +1 per kolom
// penerimaan yang aktif (Receiving dan/atau Return).
func blockWidth(opts Options) int {
	n := len(txCols)
	if recvOn(opts) {
		n++
	}
	if retOn(opts) {
		n++
	}
	return n
}

// layoutHeader menyusun daftar judul kolom blok transaksi sesuai opsi, dan
// mengembalikan peta POSISI di txCols → POSISI FINAL di sheet (setelah
// penyisipan Receiving/Return).
func layoutHeader(opts Options) (headers []string, pos []int) {
	pos = make([]int, len(txCols))
	extra := 0
	headers = make([]string, 0, blockWidth(opts))
	for c, ci := range txCols {
		// Sisipkan kolom penerimaan tepat SEBELUM kolom ke-recvPos, yaitu
		// sesudah CpuIssuing (posisi 8).
		if c == recvPos {
			if recvOn(opts) {
				headers = append(headers, recvLabel)
				extra++
			}
			if retOn(opts) {
				headers = append(headers, retLabel)
				extra++
			}
		}
		pos[c] = c + extra
		headers = append(headers, importer.Columns[ci])
	}
	return headers, pos
}

// isReceipt true bila transaksi adalah penerimaan BPBPH (Transaction Number
// mengandung "BPBPH"). Baris ini mengisi kolom "Receiving".
func isReceipt(t importer.Trans) bool {
	return strings.Contains(strings.ToUpper(trimSpace(t.Cells[txNumCol])), "BPBPH")
}

// isReturn true bila transaksi adalah penerimaan ADZPH (Transaction Number
// mengandung "ADZPH"). Baris ini mengisi kolom "Return".
func isReturn(t importer.Trans) bool {
	return strings.Contains(strings.ToUpper(trimSpace(t.Cells[txNumCol])), "ADZPH")
}

// recvQty = jumlah penerimaan satu transaksi: Qty Received (fallback Gross
// Qty Received bila kolom Qty Received kosong).
func recvQty(t importer.Trans) float64 {
	if q := importer.ParseNum(t.Cells[txQtyRecvCol]); q != 0 {
		return q
	}
	return importer.ParseNum(t.Cells[txQtyGrossCol])
}

// txNumeric = posisi (0-based dlm 14 kolom export) yang ditulis sbg number:
// Gross Qty Received, Qty Received, Qty Issuing.
var txNumeric = map[int]bool{6: true, 7: true, 8: true}

// Indeks kolom di array 16 sel Trans.Cells.
const (
	txNumCol      = 11 // Transaction Number (filter ADZPH / BPBPH)
	txQtyGrossCol = 7  // Gross Qty Received
	txQtyRecvCol  = 8  // Qty Received
)

// blockCols = lebar blok normal (A..N).
const blockCols = 14

// Options = opsi export dari UI. Nil yang dikirim server sudah berisi default
// (ADZPH buang, BPBPH buang, item tanpa mutasi in/out dilewati, hanya item
// ber-"RMB." yang diexport, grouping tidak di-collapse).
type Options struct {
	ExcludeADZPH   bool // buang transaksi ber-ADZPH
	ExcludeBPBPH   bool // buang transaksi ber-BPBPH
	SkipNoTx       bool // lewati item tanpa transaksi in/out (Qty Received & Issuing = 0)
	OnlyRMB        bool // hanya item yang Item Code-nya mengandung "RMB."
	CollapseGroups bool // grouping outline langsung ter-collapse (baris detail hidden)
	// SplitRM: selain sheet Global, buat sheet "RM 1" & "RM 2" yang hanya berisi
	// transaksi dengan Ref IO mengandung salah satu prefix di RM1 / RM2.
	SplitRM bool
	RM1     []string // prefix Ref IO untuk sheet "RM 1" (default PK1,PK2,PK3,PK8)
	RM2     []string // prefix Ref IO untuk sheet "RM 2" (default PK5,PK6,PK7)
	// ExcludeCodes: item yang Item Code-nya cocok dibuang dari SEMUA sheet
	// (Global, RM, Rekap, Rangkuman). Pencocokan = sama persis ATAU kode
	// berawalan entri + "." (jadi "RMB.WATERGLS.BE50/51" membuang BE50 & BE51).
	ExcludeCodes []string
	// ShowFormula: sel angka penting (saldo akhir, Receiving, Return, total
	// rekap) ditulis sebagai RUMUS Excel supaya asal angkanya bisa ditelusuri.
	ShowFormula bool
}

// DefaultExcludeCodes item yang default dibuang dari export.
var DefaultExcludeCodes = []string{
	"RMB.WATERGLS.BE50/51",
	"RMB.BODY0000.AFALPUTIH",
	"RMB.BODY0000.PECAHSFDF",
}

// normCode uppercase + buang spasi, agar "PECAH SF DF" == "PECAHSFDF".
func normCode(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, " ", "")
	return s
}

// codeExcluded true bila kode item cocok dengan salah satu entri ExcludeCodes.
// Entri dianggap PREFIX: "RMB.WATERGLS.BE50/51" membuang BE50 & BE51, dan
// "RMB.BODY0000.AFALPUTIH" membuang juga kode yang lebih panjang berawalan itu.
func codeExcluded(code string, list []string) bool {
	c := normCode(code)
	if c == "" {
		return false
	}
	for _, e := range list {
		for _, alt := range expandCodeEntry(e) {
			if alt != "" && strings.HasPrefix(c, alt) {
				return true
			}
		}
	}
	return false
}

// expandCodeEntry memecah entri "prefix/A/B" menjadi kode utuh tiap varian.
// Contoh: "RMB.WATERGLS.BE50/51" → ["RMB.WATERGLS.BE50", "RMB.WATERGLS.BE51"].
// Bagian numerik di belakang "/" mewarisi prefix huruf segmen terakhir ("BE").
func expandCodeEntry(e string) []string {
	n := normCode(e)
	if n == "" {
		return nil
	}
	out := []string{n}
	i := strings.LastIndex(n, ".")
	if i < 0 || !strings.Contains(n[i:], "/") {
		return out
	}
	prefix, tail := n[:i+1], n[i+1:]
	lead := ""
	for _, r := range tail {
		if r >= '0' && r <= '9' {
			break
		}
		lead += string(r)
	}
	for _, alt := range strings.Split(tail, "/") {
		if alt == "" {
			continue
		}
		if !strings.ContainsAny(alt, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") && lead != "" {
			alt = lead + alt
		}
		out = append(out, prefix+alt)
	}
	return out
}

// refInRM true bila refIO mengandung salah satu prefix (abaikan besar/kecil
// huruf). Prefix kosong diabaikan.
func refInRM(refIO string, prefixes []string) bool {
	u := strings.ToUpper(refIO)
	for _, p := range prefixes {
		p = strings.ToUpper(strings.TrimSpace(p))
		if p != "" && strings.Contains(u, p) {
			return true
		}
	}
	return false
}

// txKept true bila satu transaksi lolos filter ADZPH/BPBPH dan filter RM
// (rmFilter kosong = tanpa filter RM).
func txKept(t importer.Trans, opts Options, rmFilter []string) bool {
	num := trimSpace(t.Cells[txNumCol])
	if opts.ExcludeADZPH && strings.Contains(num, "ADZPH") {
		return false
	}
	if opts.ExcludeBPBPH && strings.Contains(num, "BPBPH") {
		return false
	}
	if len(rmFilter) > 0 && !refInRM(trimSpace(t.RefIO), rmFilter) {
		return false
	}
	return true
}

// txKeptSheet = txKept + aturan khusus sheet RM: baris penerimaan BPBPH /
// ADZPH bersifat NETRAL RM (tidak diatribusikan ke RM mana pun), jadi tetap
// ditulis di sheet RM 1 / RM 2 agar kolom Receiving / Return tidak kosong.
// Penyaringan RM hanya berlaku untuk transaksi issuing (yang punya Ref IO).
func txKeptSheet(t importer.Trans, opts Options, rmFilter []string) bool {
	if !txKept(t, opts, nil) {
		return false
	}
	if len(rmFilter) == 0 {
		return true
	}
	if (recvOn(opts) && isReceipt(t)) || (retOn(opts) && isReturn(t)) {
		return true
	}
	return refInRM(trimSpace(t.RefIO), rmFilter)
}

// itemMatches true bila item lolos filter tingkat item DAN (bila rmFilter
// aktif) masih punya minimal satu transaksi yang lolos filter RM.
func itemMatches(it *importer.Item, opts Options, rmFilter []string) bool {
	if codeExcluded(it.Code, opts.ExcludeCodes) {
		return false
	}
	if opts.OnlyRMB && !codeHasRMB(it.Code) {
		return false
	}
	if opts.SkipNoTx && !itemHasMovement(it) {
		return false
	}
	if len(rmFilter) == 0 {
		return true
	}
	for _, t := range it.Trans {
		if txKept(t, opts, rmFilter) {
			return true
		}
	}
	return false
}

// itemHasMovement true bila item punya minimal 1 transaksi dengan qty in/out
// tidak nol. Item tanpa mutasi = tidak masuk/keluar.
func itemHasMovement(it *importer.Item) bool {
	for _, t := range it.Trans {
		if t.QtyIn != 0 || t.QtyOut != 0 {
			return true
		}
	}
	return false
}

// codeHasRMB true bila Item Code mengandung "RMB." (abaikan besar/kecil huruf).
func codeHasRMB(code string) bool {
	return strings.Contains(strings.ToUpper(code), "RMB.")
}

// colLetter mengubah indeks 0-based → huruf kolom (0=A, 25=Z, 26=AA, 27=AB,
// 701=ZZ, 702=AAA). (Versi lama hanya benar sampai Z → kolom blok ke-2/3 salah
// alamat dan header-nya kosong sehingga Excel menamainya "ColumnN".)
func colLetter(i int) string {
	out := ""
	for i++; i > 0; i = (i - 1) / 26 {
		r := (i - 1) % 26
		out = string(rune('A'+r)) + out
	}
	return out
}

// styles = kumpulan style excelize yang dibuat SEKALI per workbook lalu
// dipakai ulang di semua sheet (style id berlaku seluruh file).
type styles struct {
	border, header, itemHeader, title, hint, num, boldNum, date, intNum, qty int
}

// Build membuat workbook dari report (untuk preamble judul + filter) dan
// daftar item terpilih (pointer ke item report, jadi urutan asli file terjaga
// bila pemanggil iterasi sesuai urutan report). opts mengatur penyaringan
// transaksi/item dan collapse grouping (lihat Options). Bila opts.SplitRM
// aktif, workbook berisi 3 sheet: Global, RM 1, RM 2.
func Build(rep *importer.Report, items []*importer.Item, opts Options) (*excelize.File, int, error) {
	f := excelize.NewFile()

	// --- style dibuat SEKALI, dipakai ulang di semua sheet (jangan per-cell) ---
	// Style border tipis = indeks 1 pada excelize styleBorders ("thin").
	thin := []excelize.Border{
		{Type: "left", Style: 1, Color: argbBlack},
		{Type: "right", Style: 1, Color: argbBlack},
		{Type: "top", Style: 1, Color: argbBlack},
		{Type: "bottom", Style: 1, Color: argbBlack},
	}
	st := styles{}
	var err error
	if st.border, err = f.NewStyle(&excelize.Style{Border: thin}); err != nil {
		return nil, 0, err
	}
	if st.header, err = f.NewStyle(&excelize.Style{
		Border:    thin,
		Font:      &excelize.Font{Bold: true, Color: argbBlack},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"D9D9D9"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	}); err != nil {
		return nil, 0, err
	}
	if st.itemHeader, err = f.NewStyle(&excelize.Style{
		Border: thin,
		Font:   &excelize.Font{Bold: true, Color: argbBlack},
		Fill:   excelize.Fill{Type: "pattern", Color: []string{"D9D9D9"}, Pattern: 1},
	}); err != nil {
		return nil, 0, err
	}
	// Judul laporan: bold tanpa border/fill.
	if st.title, err = f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Color: argbBlack},
	}); err != nil {
		return nil, 0, err
	}
	// hintStyle: teks petunjuk collapse — italic + abu-abu, TANPA border
	// (bukan bagian table). Dibuat SEKALI, dipakai ulang.
	if st.hint, err = f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Italic: true, Color: argbGray},
	}); err != nil {
		return nil, 0, err
	}
	// Header tanggal (rekap harian): fill abu + border + format DATE walau
	// nilainya serial Excel, jadi Excel menampilkan 2026-11-02.
	if st.date, err = f.NewStyle(&excelize.Style{
		Border:       thin,
		Font:         &excelize.Font{Bold: true, Color: argbBlack},
		Fill:         excelize.Fill{Type: "pattern", Color: []string{"D9D9D9"}, Pattern: 1},
		CustomNumFmt: &dateFmtRev,
		Alignment:    &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true},
	}); err != nil {
		return nil, 0, err
	}
	// Angka rekap: border tipis + format ribuan tanpa 0 berlebih.
	if st.num, err = f.NewStyle(&excelize.Style{
		Border:       thin,
		CustomNumFmt: &numFmtRev,
		Alignment:    &excelize.Alignment{Horizontal: "right"},
	}); err != nil {
		return nil, 0, err
	}
	// Angka total: bold + border + format sama.
	if st.boldNum, err = f.NewStyle(&excelize.Style{
		Border:       thin,
		Font:         &excelize.Font{Bold: true, Color: argbBlack},
		CustomNumFmt: &numFmtRev,
		Alignment:    &excelize.Alignment{Horizontal: "right"},
	}); err != nil {
		return nil, 0, err
	}
	// Angka bulat (jumlah hari aktif): format ribuan tanpa desimal.
	if st.intNum, err = f.NewStyle(&excelize.Style{
		Border:       thin,
		CustomNumFmt: &numFmtIntRev,
		Alignment:    &excelize.Alignment{Horizontal: "right"},
	}); err != nil {
		return nil, 0, err
	}
	// Kolom kuantitas transaksi (Qty Received/Issuing/Receiving/Return):
	// format Indonesia yang sama, dipakai pengganti borderStyle di kolom angka.
	if st.qty, err = f.NewStyle(&excelize.Style{
		Border:       thin,
		CustomNumFmt: &numFmtRev,
		Alignment:    &excelize.Alignment{Horizontal: "right"},
	}); err != nil {
		return nil, 0, err
	}

	// Nama Excel Table harus unik SE-LINTAS sheet → satu counter bersama.
	blockSeq := 0
	firstSheet := "Sheet1"
	count, lastRow, err := writeSheetRows(f, firstSheet, rep, items, opts, nil, st, &blockSeq)
	if err != nil {
		return nil, 0, err
	}
	mainSheets := []struct {
		name    string
		lastRow int
	}{{firstSheet, lastRow}}
	if opts.SplitRM {
		if err := f.SetSheetName(firstSheet, "Global"); err != nil {
			return nil, 0, err
		}
		mainSheets[0].name = "Global"
		sheets := []struct {
			name string
			rm   []string
		}{
			{"RM 1", opts.RM1},
			{"RM 2", opts.RM2},
		}
		for _, s := range sheets {
			if _, err := f.NewSheet(s.name); err != nil {
				return nil, 0, err
			}
			_, lr, err := writeSheetRows(f, s.name, rep, items, opts, s.rm, st, &blockSeq)
			if err != nil {
				return nil, 0, err
			}
			mainSheets = append(mainSheets, struct {
				name    string
				lastRow int
			}{s.name, lr})
		}
	}
	// Autofit lebar kolom sheet laporan (Global / RM 1 / RM 2) supaya angka
	// tidak tampil "#####" dan item tidak terpotong.
	for _, ms := range mainSheets {
		if err := autoFitSheet(f, ms.name, blockWidth(opts), ms.lastRow, 60); err != nil {
			return nil, 0, err
		}
	}

	// --- Sheet rekap (selalu dibuat): 3 sheet Rekap Harian + 3 sheet Rangkuman ---
	// (varian gabungan RM 1 & RM 2, RM 1 saja, RM 2 saja).
	ag := collectAgg(rep, items, opts)
	for _, b := range blokRekap {
		if _, err := f.NewSheet(b.nama); err != nil {
			return nil, 0, err
		}
		if err := writeRekapSheet(f, rep, ag, st, b, opts); err != nil {
			return nil, 0, err
		}
	}
	for _, b := range blokRangkuman {
		if _, err := f.NewSheet(b.nama); err != nil {
			return nil, 0, err
		}
		if err := writeSummarySheet(f, rep, ag, st, b, opts); err != nil {
			return nil, 0, err
		}
	}
	return f, count, nil
}

// writeSheet menulis satu sheet lengkap (preamble + petunjuk + blok item).
// rmFilter kosong = semua transaksi (sheet Global); selain itu hanya item &
// transaksi yang Ref IO-nya mengandung salah satu prefix rmFilter.
func writeSheet(f *excelize.File, sheet string, rep *importer.Report, items []*importer.Item,
	opts Options, rmFilter []string, st styles, blockSeq *int) (int, error) {
	n, _, err := writeSheetRows(f, sheet, rep, items, opts, rmFilter, st, blockSeq)
	return n, err
}

// writeSheetRows sama dengan writeSheet tapi juga mengembalikan baris terakhir
// yang terpakai (untuk autofit lebar kolom).
func writeSheetRows(f *excelize.File, sheet string, rep *importer.Report, items []*importer.Item,
	opts Options, rmFilter []string, st styles, blockSeq *int) (int, int, error) {

	row := 1
	// --- PREAMBLE: judul + blok Filter/Parameter (1x, di paling atas) ---
	if rep != nil {
		for _, prow := range rep.Preamble {
			if err := writePreambleRow(f, sheet, row, prow, st.title); err != nil {
				return 0, 0, err
			}
			row++
		}
	}
	// Tulis 1 baris petunjuk collapse (merge A:N, italic+abu, tanpa border) —
	// HANYA 1x per sheet, persis di bawah 18 baris preamble. Lalu 1 baris
	// kosong sebelum blok item pertama (total offset +2 baris).
	hintRow := row
	if err := f.SetCellValue(sheet, fmt.Sprintf("A%d", hintRow), hintText); err != nil {
		return 0, 0, err
	}
	if err := f.MergeCell(sheet, fmt.Sprintf("A%d", hintRow), fmt.Sprintf("N%d", hintRow)); err != nil {
		return 0, 0, err
	}
	if err := f.SetCellStyle(sheet, fmt.Sprintf("A%d", hintRow), fmt.Sprintf("A%d", hintRow), st.hint); err != nil {
		return 0, 0, err
	}
	row++ // baris petunjuk
	row++ // 1 baris kosong pemisah antara petunjuk dan blok item pertama

	count := 0
	for _, it := range items {
		if it == nil {
			continue
		}
		// Filter tingkat item (RMB. / tanpa mutasi) + filter RM bila aktif.
		if !itemMatches(it, opts, rmFilter) {
			continue
		}
		if count > 0 {
			row++ // 1 baris kosong pemisah antar item
		}
		n, err := writeBlock(f, sheet, row, *blockSeq, it, opts, rmFilter, st)
		if err != nil {
			return 0, 0, err
		}
		*blockSeq = *blockSeq + 1
		row += n
		count++
	}
	// Properti sheet dipasang SETELAH semua blok (AutoFilter lama dahulu
	// menimpa sheetPr; kini tiap blok memakai Excel Table, tapi tetap dipasang
	// di akhir agar outlinePr summaryBelow pasti utuh utk grouping).
	if err := f.SetSheetProps(sheet, &excelize.SheetPropsOptions{
		OutlineSummaryBelow: boolPtr(true),
	}); err != nil {
		return 0, 0, err
	}
	return count, row - 1, nil
}

// writePreambleRow menulis satu baris preamble (16 kolom). Sel berisi
// "\u200e" (left-to-right mark) diperlakukan kosong. Merge judul A:P (baris
// dengan teks judul) atau C:P (baris filter), label di A + nilai di B.
func writePreambleRow(f *excelize.File, sheet string, row int, prow []string, titleStyle int) error {
	return writePreambleRowW(f, sheet, row, prow, titleStyle, len(importer.Columns)-1)
}

// writePreambleRowW sama seperti writePreambleRow tapi lebar merge ditentukan
// pemanggil (sheet rekap memakai kolom lebih banyak dari 16).
func writePreambleRowW(f *excelize.File, sheet string, row int, prow []string, titleStyle, lastIdx int) error {
	get := func(c int) string {
		if c < len(prow) {
			return cleanMark(prow[c])
		}
		return ""
	}
	a, b := get(0), get(1)
	if a != "" {
		if err := f.SetCellValue(sheet, fmt.Sprintf("A%d", row), a); err != nil {
			return err
		}
	}
	if b != "" {
		if err := f.SetCellValue(sheet, fmt.Sprintf("B%d", row), b); err != nil {
			return err
		}
	}
	// Sisanya (C..P) ditulis apa adanya bila ada isinya (umumnya kosong).
	for c := 2; c < len(importer.Columns); c++ {
		if v := get(c); v != "" {
			if err := f.SetCellValue(sheet, fmt.Sprintf("%s%d", colLetter(c), row), v); err != nil {
				return err
			}
		}
	}
	// Merge + bold judul.
	lastCol := colLetter(lastIdx)
	if a == "Laporan Detail Item Transaksi" && b == "" {
		if err := f.MergeCell(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("%s%d", lastCol, row)); err != nil {
			return err
		}
		return f.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("A%d", row), titleStyle)
	}
	if a != "" || b != "" {
		return f.MergeCell(sheet, fmt.Sprintf("C%d", row), fmt.Sprintf("%s%d", lastCol, row))
	}
	return nil
}

// cleanMark mengembalikan "" bila sel hanya berisi left-to-right/right-to-left
// mark, selain itu string aslinya TANPA memangkas spasi (label seperti
// "Periode awal" / "Sub Io" wajib mempertahankan spasi agar merge judul
// "Laporan Detail Item Transaksi" tetap cocok).
func cleanMark(s string) string {
	s = strings.Trim(s, "\u200e\u200f")
	if s == "" {
		return ""
	}
	return s
}

// boolPtr mengembalikan pointer ke bool (utk SheetPropsOptions).
func boolPtr(b bool) *bool { return &b }

// writeBlock menulis SATU blok table utk satu item mulai baris start,
// mengembalikan jumlah baris terpakai. blockIndex = indeks blok (utk nama
// Excel Table unik).
//
// Tata letak blok (v0.4.0, kolom = urutan IMPORT tanpa Beg/End Balance):
//
//	r+0   INFO ITEM   : A..F nilai (Code..Uom), merge A:F, bold+fill abu.
//	                     G..N kosong tapi tetap diberi border.
//	r+1   HEADER trx  : 14 label kolom (importer.Columns via txCols).
//	                     >>> baris pertama EXCEL TABLE.
//	r+2   SALDO AWAL  : A = "Saldo Awal" (merge A:F), H = ParseNum(BegBal).
//	                     >>> baris DATA PERTAMA, tepat di bawah header table.
//	r+3.. transaksi   : urut Ref IO, 14 kolom, outlineLevel = 1 (grouping).
//	terakhir SALDO AKHIR: A = label (merge A:F), H = ParseNum(EndBal)
//	                     (BUKAN total Qty Issuing); outlineLevel = 1.
//
// Tiap blok transaksi jadi Excel Table (ListObject) dgn dropdown filter
// sendiri; rentang table HANYA header + baris transaksi (tanpa baris saldo /
// info item). Grouping outline tetap utuh.
func writeBlock(f *excelize.File, sheet string, start, blockIndex int, it *importer.Item,
	opts Options, rmFilter []string, st styles) (int, error) {

	// Sort Ref IO alfabetis DI DALAM grup (stabil: tie → urutan asli).
	trs := make([]importer.Trans, len(it.Trans))
	copy(trs, it.Trans)
	sort.SliceStable(trs, func(i, j int) bool {
		return trs[i].RefIO < trs[j].RefIO
	})

	r := start

	// --- baris r+0: INFO ITEM (nilai A..F), merge A:F ---
	info := []string{
		trimSpace(it.Code), trimSpace(it.Name), trimSpace(it.SubIo),
		trimSpace(it.Location), trimSpace(it.Lot), trimSpace(it.Uom),
	}
	for c, v := range info {
		if err := f.SetCellValue(sheet, fmt.Sprintf("%s%d", colLetter(c), r), v); err != nil {
			return 0, err
		}
	}
	if err := f.MergeCell(sheet, fmt.Sprintf("A%d", r), fmt.Sprintf("F%d", r)); err != nil {
		return 0, err
	}
	if err := applyStyleRow(f, sheet, r, st.itemHeader); err != nil {
		return 0, err
	}
	r++

	// --- baris r+1: HEADER transaksi (14 kolom urutan IMPORT + Receiving/Return) ---
	width := blockWidth(opts)
	headerRow := r
	headers, pos := layoutHeader(opts)
	for c, h := range headers {
		cell := fmt.Sprintf("%s%d", colLetter(c), r)
		if err := f.SetCellValue(sheet, cell, h); err != nil {
			return 0, err
		}
		if err := f.SetCellStyle(sheet, cell, cell, st.header); err != nil {
			return 0, err
		}
	}
	r++

	// Indeks kolom kuantitas di sheet (setelah penyisipan) untuk rumus saldo.
	qtyRecvCol := pos[7]                   // Qty Received
	qtyOutCol := pos[8]                    // Qty Issuing
	recvCol := recvPos                     // posisi kolom Receiving
	retCol := recvPos + btoi(recvOn(opts)) // posisi kolom Return (bergeser bila Receiving ada)

	// --- baris r+2: SALDO AWAL (label merge A:F, nilai di kolom Qty Received) ---
	saldoAwalRow := r
	if err := writeSaldoRow(f, sheet, r, "Saldo Awal", importer.ParseNum(it.BegBal),
		width, qtyRecvCol, st); err != nil {
		return 0, err
	}
	r++

	// --- baris r+3+: transaksi item (urut Ref IO) — di-group outline level 1 ---
	firstTxRow := r
	lastTxRow := 0
	for _, t := range trs {
		if !txKeptSheet(t, opts, rmFilter) {
			continue
		}
		for c, ci := range txCols {
			cell := fmt.Sprintf("%s%d", colLetter(pos[c]), r)
			if txNumeric[c] {
				s := trimSpace(t.Cells[ci])
				if s == "" {
					if err := f.SetCellValue(sheet, cell, ""); err != nil {
						return 0, err
					}
				} else if err := f.SetCellValue(sheet, cell, importer.ParseNum(s)); err != nil {
					return 0, err
				}
			} else if err := f.SetCellValue(sheet, cell, trimSpace(t.Cells[ci])); err != nil {
				return 0, err
			}
			cs := st.border
			if txNumeric[c] {
				cs = st.qty
			}
			if err := f.SetCellStyle(sheet, cell, cell, cs); err != nil {
				return 0, err
			}
		}
		// Kolom Receiving: hanya baris penerimaan BPBPH yang berisi Qty
		// Received; baris lain dibiarkan kosong (bukan angka 0).
		if recvOn(opts) {
			cell := fmt.Sprintf("%s%d", colLetter(recvCol), r)
			if isReceipt(t) {
				if err := f.SetCellValue(sheet, cell, recvQty(t)); err != nil {
					return 0, err
				}
			}
			if err := f.SetCellStyle(sheet, cell, cell, st.qty); err != nil {
				return 0, err
			}
			if opts.ShowFormula && isReceipt(t) {
				if err := formulaMirror(f, sheet, colLetter(recvCol), r, qtyRecvCol); err != nil {
					return 0, err
				}
			}
		}
		// Kolom Return: sama seperti Receiving tapi untuk baris ADZPH.
		if retOn(opts) {
			cell := fmt.Sprintf("%s%d", colLetter(retCol), r)
			if isReturn(t) {
				if err := f.SetCellValue(sheet, cell, recvQty(t)); err != nil {
					return 0, err
				}
			}
			if err := f.SetCellStyle(sheet, cell, cell, st.qty); err != nil {
				return 0, err
			}
			if opts.ShowFormula && isReturn(t) {
				if err := formulaMirror(f, sheet, colLetter(retCol), r, qtyRecvCol); err != nil {
					return 0, err
				}
			}
		}
		// Baris transaksi masuk grup outline level 1 (bisa di-collapse/expand).
		if err := f.SetRowOutlineLevel(sheet, r, 1); err != nil {
			return 0, err
		}
		// Opsi grouping collapse: sembunyikan baris detail sejak awal. Excel
		// menampilkan grup sebagai ter-collapse (tombol + di margin).
		if opts.CollapseGroups {
			if err := f.SetRowVisible(sheet, r, false); err != nil {
				return 0, err
			}
		}
		lastTxRow = r
		r++
	}

	// --- Excel Table per blok: header + baris transaksi saja (A..O / A..N) ---
	if lastTxRow > 0 {
		if err := addBlockTable(f, sheet, blockIndex, it.Code, headerRow, lastTxRow, width); err != nil {
			return 0, err
		}
	}
	// Bila semua transaksi terbuang (sisa 0), blok tetap utuh: info item +
	// header table + Saldo Awal + Saldo Akhir tanpa baris transaksi, tanpa
	// table/filter (excelize menolak table 1 baris → hindari file korup).

	// --- baris terakhir blok: SALDO AKHIR (EndBal di kolom Qty Received) ---
	saldoAkhirRow := r
	if err := writeSaldoRow(f, sheet, r, "Saldo Akhir", importer.ParseNum(it.EndBal),
		width, qtyRecvCol, st); err != nil {
		return 0, err
	}
	// Opsi Show Formula: ganti Saldo Akhir dengan rumus yang bisa ditelusuri,
	// dan kolom Receiving/Return jadi rumus penunjuk kolom asalnya.
	if opts.ShowFormula {
		if err := formulaSaldoAkhir(f, sheet, saldoAwalRow, saldoAkhirRow, firstTxRow, lastTxRow,
			qtyRecvCol, qtyRecvCol, qtyOutCol); err != nil {
			return 0, err
		}
	}
	// Baris Saldo Akhir juga bagian grup outline level 1 (ringkasan di bawah).
	if err := f.SetRowOutlineLevel(sheet, r, 1); err != nil {
		return 0, err
	}
	r++

	return r - start, nil
}

// writeSaldoRow menulis satu baris saldo (Saldo Awal / Saldo Akhir) sebagai
// BARIS DATA biasa — TANPA merge, TANPA fill/bold (bukan bagian header):
// label di A, nilai di kolom qtyCol (kolom Qty Received), semua cell hanya
// diberi border tipis seperti baris transaksi. Ini mencegah baris saldo tampak
// seperti lanjutan header dan menghindari merge yang membuat Excel menganggap
// file korup. Formula (bila diminta) dipasang di valCell.
func writeSaldoRow(f *excelize.File, sheet string, row int, label string, val float64,
	width, qtyCol int, st styles) error {
	if err := f.SetCellValue(sheet, fmt.Sprintf("A%d", row), label); err != nil {
		return err
	}
	// Sengaja TIDAK merge A:F — merge di baris tepat di bawah table range
	// membuat Excel menandai file bermasalah.
	if err := applyStyleRowW(f, sheet, row, width, st.border); err != nil {
		return err
	}
	if err := f.SetCellValue(sheet, fmt.Sprintf("%s%d", colLetter(qtyCol), row), val); err != nil {
		return err
	}
	return f.SetCellStyle(sheet, fmt.Sprintf("%s%d", colLetter(qtyCol), row),
		fmt.Sprintf("%s%d", colLetter(qtyCol), row), st.qty)
}

// formulaSaldoAkhir memasang SALDO AKHIR sebagai RUMUS yang bisa ditelusuri:
//
//	=SaldoAwal + SUM(Qty Received seluruh transaksi) - SUM(Qty Issuing seluruh transaksi)
//
// Penerimaan BPBPH (Receiving) & ADZPH (Return) TIDAK ditambahkan lagi karena
// nilainya sudah termasuk di kolom Qty Received — kalau ikut dijumlah akan
// terhitung dua kali. Rumus ditaruh di kolom nilai saldo (kolom Qty Received),
// posisi yang sama dengan saldo biasa.
func formulaSaldoAkhir(f *excelize.File, sheet string, saldoAwalRow, saldoAkhirRow, firstTxRow, lastTxRow,
	valCol, qtyRecvCol, qtyOutCol int) error {
	cell := fmt.Sprintf("%s%d", colLetter(valCol), saldoAkhirRow)
	val := colLetter(valCol)
	in := colLetter(qtyRecvCol)
	out := colLetter(qtyOutCol)
	formula := fmt.Sprintf("=%s%d", val, saldoAwalRow)
	if lastTxRow >= firstTxRow {
		formula += fmt.Sprintf("+SUM(%s%d:%s%d)-SUM(%s%d:%s%d)",
			in, firstTxRow, in, lastTxRow, out, firstTxRow, out, lastTxRow)
	}
	if err := f.SetCellFormula(sheet, cell, formula); err != nil {
		return err
	}
	return nil
}

// formulaMirror mengganti nilai kolom Receiving / Return menjadi RUMUS yang
// menunjuk kolom asalnya (Qty Received baris itu), sehingga saat Show Formula
// aktif terlihat jelas angka itu berasal dari mana.
func formulaMirror(f *excelize.File, sheet, col string, row int, srcCol int) error {
	if _, err := f.GetCellValue(sheet, fmt.Sprintf("%s%d", col, row)); err != nil {
		return err
	}
	return f.SetCellFormula(sheet, fmt.Sprintf("%s%d", col, row),
		fmt.Sprintf("=%s%d", colLetter(srcCol), row))
}

// addBlockTable menjadikan rentang [headerRow..lastTxRow] × A..N sebuah Excel
// Table (ListObject) dgn dropdown filter independen per blok. Nama table unik
// dari indeks blok + Item Code tersanitasi; style netral (tanpa stripes) agar
// border kustom tetap tampil. Tidak menyentuh sheetPr → grouping outline utuh.
func addBlockTable(f *excelize.File, sheet string, blockIndex int, code string,
	headerRow, lastTxRow, width int) error {
	name := fmt.Sprintf("T%d_%s", blockIndex, sanitizeTableName(code))
	return f.AddTable(sheet, &excelize.Table{
		Name:              name,
		Range:             fmt.Sprintf("A%d:%s%d", headerRow, colLetter(width-1), lastTxRow),
		StyleName:         "",
		ShowRowStripes:    boolPtr(false),
		ShowColumnStripes: false,
		ShowFirstColumn:   false,
		ShowLastColumn:    false,
	})
}

// sanitizeTableName mengubah kode item jadi bagian nama Excel Table yang sah:
// hanya huruf/angka/underscore, sisanya diganti underscore (Excel melarang
// spasi & karakter aneh pada nama table).
func sanitizeTableName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := b.String()
	if out == "" {
		out = "item"
	}
	return out
}

// applyStyleRow memberi style pada seluruh kolom blok (A..N) satu baris.
func applyStyleRow(f *excelize.File, sheet string, row, style int) error {
	return applyStyleRowW(f, sheet, row, blockCols, style)
}

// applyStyleRowW sama tapi lebar blok ditentukan pemanggil (blok transaksi
// bisa 15 kolom saat kolom Receiving aktif).
func applyStyleRowW(f *excelize.File, sheet string, row, width, style int) error {
	for c := 0; c < width; c++ {
		cell := fmt.Sprintf("%s%d", colLetter(c), row)
		if err := f.SetCellStyle(sheet, cell, cell, style); err != nil {
			return err
		}
	}
	return nil
}

// WriteBytes serialisasi workbook ke byte (untuk diunduh / disimpan).
func WriteBytes(f *excelize.File) ([]byte, error) {
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Serve mengirim workbook sbg unduhan .xlsx. opts mengatur penyaringan
// transaksi/item dan collapse grouping (lihat Options).
func Serve(w http.ResponseWriter, rep *importer.Report, items []*importer.Item, baseName string,
	opts Options) error {
	f, rows, err := Build(rep, items, opts)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := WriteBytes(f)
	if err != nil {
		return err
	}
	name := fmt.Sprintf("%s_%s.xlsx", baseName, time.Now().Format("20060102-150405"))
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(b)))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b)
	_ = rows
	return nil
}

// trimSpace memperlakukan spasi-only / zero-width sebagai kosong.
func trimSpace(s string) string {
	out := ""
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\u200e' || r == '\u200f' || r == '\u00a0' {
			continue
		}
		out += string(r)
	}
	return out
}
