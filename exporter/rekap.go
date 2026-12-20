package exporter

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/ragiljarvis-max/pkm-detail/importer"
	"github.com/xuri/excelize/v2"
)

// agg = hasil pra-hitung untuk sheet "Rekap Harian" & "Rangkuman".
// Semua angka dihitung dari transaksi yang lolos filter export (ADZPH/BPBPH,
// ExcludeCodes, OnlyRMB, SkipNoTx) — TANPA filter RM, karena atribusi RM
// dilakukan per transaksi lewat Ref IO (RM 1: PK1/2/3/8, RM 2: PK5/6/7).
type agg struct {
	Dates     []string              // tanggal (YYYY-MM-DD) urut naik; noDateKey paling akhir
	DateNums  []float64             // tanggal sebagai serial Excel (sel date sungguhan), 0 = tanpa tanggal
	Rows      []*aggRow             // urut item asli file
	DayRM     map[string][2]float64 // tanggal → total issuing [RM 1, RM 2]
	DayRecv   map[string]float64    // tanggal → total receiving BPBPH (bukan per RM)
	DayRet    map[string]float64    // tanggal → total return ADZPH (bukan per RM)
	Active    [2]int                // jumlah tanggal (union) yang punya issuing per RM
	RecvTotal float64               // total receiving seluruh item
	RetTotal  float64               // total return seluruh item
}

type aggRow struct {
	Code, Name, Uom string
	BegBal          float64
	Days            map[string][2]float64 // tanggal → [RM 1, RM 2]
	RM              [2]float64            // total issuing per RM
	ActiveDays      [2]int                // jumlah tanggal dengan issuing > 0 per RM
	Recv            map[string]float64    // tanggal → receiving BPBPH item ini
	RecvTotal       float64               // total receiving item ini
	RecvDays        int                   // jumlah tanggal dengan receiving > 0
	Ret             map[string]float64    // tanggal → return ADZPH item ini
	RetTotal        float64               // total return item ini
	RetDays         int                   // jumlah tanggal dengan return > 0
}

func (r *aggRow) total() float64 { return r.RM[0] + r.RM[1] }

// avg = rata² issuing per hari aktif; 0 bila tidak ada hari aktif (tanpa #DIV/0).
func (r *aggRow) avg(rm int) float64 {
	if r.ActiveDays[rm] == 0 {
		return 0
	}
	return r.RM[rm] / float64(r.ActiveDays[rm])
}

// rmTables melengkapi prefix Ref IO dengan default bila daftar kosong.
func rmTables(opts Options) ([]string, []string) {
	rm1, rm2 := opts.RM1, opts.RM2
	if len(rm1) == 0 {
		rm1 = []string{"PK1", "PK2", "PK3", "PK8"}
	}
	if len(rm2) == 0 {
		rm2 = []string{"PK5", "PK6", "PK7"}
	}
	return rm1, rm2
}

// rmOf → 0 = RM 1, 1 = RM 2, -1 = bukan transaksi RM.
func rmOf(refIO string, opts Options) int {
	if refInRM(refIO, opts.RM1) {
		return 0
	}
	if refInRM(refIO, opts.RM2) {
		return 1
	}
	return -1
}

// collectAgg membangun statistik harian per item dari transaksi issuing.
func collectAgg(rep *importer.Report, items []*importer.Item, opts Options) *agg {
	o := opts
	o.RM1, o.RM2 = rmTables(opts)
	a := &agg{DayRM: map[string][2]float64{}, DayRecv: map[string]float64{}, DayRet: map[string]float64{}}
	seenDay := map[string]bool{}
	// markDay mencatat tanggal ke daftar Dates SEKALI saja (urutan dirapikan
	// belakangan; receiving & issuing bisa menyumbang tanggal yang sama).
	markDay := func(day string) {
		if !seenDay[day] {
			seenDay[day] = true
			a.Dates = append(a.Dates, day)
		}
	}

	for _, it := range items {
		if it == nil || !itemMatches(it, o, nil) {
			continue
		}
		r := &aggRow{
			Code: cleanMark(it.Code), Name: cleanMark(it.Name), Uom: cleanMark(it.Uom),
			BegBal: importer.ParseNum(it.BegBal), Days: map[string][2]float64{},
			Recv: map[string]float64{}, Ret: map[string]float64{},
		}
		for _, t := range it.Trans {
			if !txKept(t, o, nil) {
				continue
			}
			// Penerimaan BPBPH (Receiving) / ADZPH (Return): masuk kolom
			// inflow masing-masing, TIDAK masuk issuing.
			kind := 0 // 0 = bukan inflow, 1 = receiving, 2 = return
			if recvOn(o) && isReceipt(t) {
				kind = 1
			} else if retOn(o) && isReturn(t) {
				kind = 2
			}
			if kind != 0 {
				if q := recvQty(t); q != 0 {
					day := importer.TransactionDateKey(t.Cells[txDateCol])
					if day == "" {
						day = noDateKey
					}
					markDay(day)
					if kind == 1 {
						a.DayRecv[day] += q
						if r.Recv[day] == 0 {
							r.RecvDays++
						}
						r.Recv[day] += q
						r.RecvTotal += q
						a.RecvTotal += q
					} else {
						a.DayRet[day] += q
						if r.Ret[day] == 0 {
							r.RetDays++
						}
						r.Ret[day] += q
						r.RetTotal += q
						a.RetTotal += q
					}
				}
				continue
			}
			out := importer.ParseNum(t.Cells[txQtyOutCol])
			if out <= 0 {
				continue // pengeluaran = Qty Issuing > 0
			}
			rm := rmOf(trimSpace(t.RefIO), o)
			if rm < 0 {
				continue
			}
			day := importer.TransactionDateKey(t.Cells[txDateCol])
			if day == "" {
				day = noDateKey
			}
			dv := a.DayRM[day]
			markDay(day)
			dv[rm] += out
			a.DayRM[day] = dv

			rv := r.Days[day]
			if rv[rm] == 0 {
				r.ActiveDays[rm]++
			}
			rv[rm] += out
			r.Days[day] = rv
			r.RM[rm] += out
		}
		// Item tanpa issuing & tanpa inflow tetap tampil bila punya saldo
		// awal (agar Saldo Awal terlihat di Rangkuman); item kosong dibuang.
		if r.total() == 0 && r.BegBal == 0 && r.RecvTotal == 0 && r.RetTotal == 0 {
			continue
		}
		a.Rows = append(a.Rows, r)
	}

	sort.SliceStable(a.Dates, func(i, j int) bool {
		if a.Dates[i] == noDateKey {
			return false
		}
		if a.Dates[j] == noDateKey {
			return true
		}
		return a.Dates[i] < a.Dates[j]
	})
	// Serial Excel per tanggal → sel header bertipe DATE, bukan teks.
	a.DateNums = make([]float64, len(a.Dates))
	for i, d := range a.Dates {
		if d == noDateKey {
			continue
		}
		if n, ok := importer.ExcelSerial(d); ok {
			a.DateNums[i] = float64(n)
		}
	}
	for _, v := range a.DayRM {
		if v[0] > 0 {
			a.Active[0]++
		}
		if v[1] > 0 {
			a.Active[1]++
		}
	}
	return a
}

// txDateCol = indeks Transaction Date di Trans.Cells.
const txDateCol = 10

// txQtyOutCol = indeks Qty Issuing di Trans.Cells.
const txQtyOutCol = 9

// writePreambleBlock menyalin 18 baris preamble laporan ke sheet.
func writePreambleBlock(f *excelize.File, sheet string, rep *importer.Report, st styles, lastIdx int) (int, error) {
	row := 1
	if rep == nil {
		return row, nil
	}
	for _, prow := range rep.Preamble {
		if err := writePreambleRowW(f, sheet, row, prow, st.title, lastIdx); err != nil {
			return 0, err
		}
		row++
	}
	return row, nil
}

// writeHeaderTitle menulis judul 1 baris (bold) di A1 — sheet rekap TIDAK
// memakai 18 baris preamble laporan (judul laporan … WAREHOUSE).
func writeHeaderTitle(f *excelize.File, sheet, title string, st styles) error {
	setStr(f, sheet, "A", 1, title)
	return styleCell(f, sheet, "A", 1, st.title)
}

// setStr tulis nilai string apa adanya (HANYA trim spasi tepi & zero-width) —
// jangan pakai trimSpace: ia membuang semua spasi sehingga "Item Code" jadi
// "ItemCode" dan nama item kehilangan spasinya.
func setStr(f *excelize.File, sheet, col string, row int, v string) {
	_ = f.SetCellValue(sheet, fmt.Sprintf("%s%d", col, row), cleanMark(v))
}

// styleCell memasang style pada satu sel.
func styleCell(f *excelize.File, sheet, col string, row, style int) error {
	cell := fmt.Sprintf("%s%d", col, row)
	return f.SetCellStyle(sheet, cell, cell, style)
}

// ---- Sheet "Rekap Harian" (3 sheet terpisah) ----

// blokRM = satu varian rekap: gabungan RM 1 + RM 2, atau salah satu RM.
type blokRM struct {
	judul string
	nama  string
	rm    []int // indeks RM yang ditampilkan (0 = RM 1, 1 = RM 2)
}

// blokRekap = tiga varian sheet rekap + rangkuman.
var blokRekap = []blokRM{
	{"REKAP PENGELUARAN HARIAN PER ITEM (RM 1 & RM 2)", "Rekap Harian RM1 & RM2", []int{0, 1}},
	{"REKAP PENGELUARAN HARIAN PER ITEM (RM 1)", "Rekap Harian RM1", []int{0}},
	{"REKAP PENGELUARAN HARIAN PER ITEM (RM 2)", "Rekap Harian RM2", []int{1}},
}

// blokRangkuman = judul + nama sheet varian rangkuman.
var blokRangkuman = []blokRM{
	{"RANGKUMAN SALDO AWAL, ISSUING & RATA-RATA PER HARI (RM 1 + RM 2)", "Rangkuman RM1 & RM2", []int{0, 1}},
	{"RANGKUMAN SALDO AWAL, ISSUING & RATA-RATA PER HARI (RM 1)", "Rangkuman RM1", []int{0}},
	{"RANGKUMAN SALDO AWAL, ISSUING & RATA-RATA PER HARI (RM 2)", "Rangkuman RM2", []int{1}},
}

// autoFit menyesuaikan lebar kolom dengan isi terpanjang (karakter maks tiap
// sel), supaya angka tidak tampil "#####" dan tidak perlu resize manual.
// Lebar minimum 9; teks sangat panjang dibatasi maxWidth.
func autoFit(f *excelize.File, sheet string, lastCol, lastRow, maxWidth int) error {
	widths := make(map[int]int)
	for r := 1; r <= lastRow; r++ {
		for c := 0; c < lastCol; c++ {
			if r > 200 && c >= 3 {
				continue // sampel cukup 200 baris pertama untuk kolom angka
			}
			v, err := f.GetCellValue(sheet, fmt.Sprintf("%s%d", colLetter(c), r))
			if err != nil || v == "" {
				continue
			}
			// Angka panjang: hitung lebar tampilan format ribuan (2.754.783,587662).
			if n := displayLen(v); n > widths[c] {
				widths[c] = n
			}
		}
	}
	for c := 0; c < lastCol; c++ {
		w := widths[c] + 3
		if w < 9 {
			w = 9
		}
		if w > maxWidth && widths[c] < 20 {
			w = maxWidth
		}
		col := colLetter(c)
		if err := f.SetColWidth(sheet, col, col, float64(w)); err != nil {
			return err
		}
	}
	return nil
}

// displayLen perkiraan lebar tampilan string (angka diberi pemisah ribuan).
func displayLen(v string) int {
	if fv, err := strconv.ParseFloat(v, 64); err == nil {
		s := strconv.FormatFloat(fv, 'f', -1, 64)
		intPart := s
		if i := strings.IndexByte(s, '.'); i >= 0 {
			intPart = s[:i]
		}
		neg := strings.HasPrefix(intPart, "-")
		if neg {
			intPart = intPart[1:]
		}
		n := len(s) + (len(intPart)-1)/3
		if neg {
			n++
		}
		return n
	}
	return len([]rune(v))
}

// freezeItemCols membekukan kolom identitas item (A..C: Item Code, Item Name,
// Uom) ditambah baris judul (baris 1) — header kolom tetap terlihat saat
// scroll ke kanan.
func freezeItemCols(f *excelize.File, sheet string, nCol int) error {
	if nCol <= 3 {
		return nil
	}
	return f.SetPanes(sheet, &excelize.Panes{
		Freeze:      true,
		XSplit:      3,
		YSplit:      1,
		TopLeftCell: "D2",
		ActivePane:  "bottomRight",
	})
}

// headerRekap1RM menulis header blok satu RM: Code | Name | Uom | <tanggal> RM n … | Total.
func headerRekap1RM(f *excelize.File, sheet string, row int, rm int, a *agg, st styles) error {
	cols := []string{"Item Code", "Item Name", "Uom"}
	for _, d := range a.Dates {
		cols = append(cols, fmt.Sprintf("%s RM %d", d, rm+1))
	}
	cols = append(cols, fmt.Sprintf("Total RM %d", rm+1))
	for i, h := range cols {
		setStr(f, sheet, colLetter(i), row, h)
		if err := styleCell(f, sheet, colLetter(i), row, st.header); err != nil {
			return err
		}
	}
	return nil
}

// inflow blok per tanggal: RM 1/2 issuing, lalu Receiving (BPBPH) dan Return
// (ADZPH) bila kolomnya aktif. Urutan ini dipakai header, data, dan TOTAL.
type dayCols struct {
	rm  []int
	rec bool
	ret bool
}

func (b blokRM) dayCols(opts Options) dayCols {
	return dayCols{rm: b.rm, rec: recvOn(opts), ret: retOn(opts)}
}

// perDay = jumlah kolom per tanggal (issuing per RM + inflow).
func (d dayCols) perDay() int { return len(d.rm) + btoi(d.rec) + btoi(d.ret) }

// writeRekapSheet menulis SATU sheet rekap untuk varian b (gabungan atau per RM):
// baris 1 judul, baris 2 header, data item, TOTAL per hari, lalu tabel Total per
// item. Kolom A..C dibekukan; lebar kolom autofit.
func writeRekapSheet(f *excelize.File, rep *importer.Report, a *agg, st styles, b blokRM, opts Options) error {
	sheet := b.nama
	d := b.dayCols(opts)
	nCol := 3 + len(a.Dates)*d.perDay() + len(d.rm) + btoi(d.rec) + btoi(d.ret)

	setStr(f, sheet, "A", 1, b.judul)
	if err := styleCell(f, sheet, "A", 1, st.title); err != nil {
		return err
	}

	// --- header (baris 2) ---
	cols := []string{"Item Code", "Item Name", "Uom"}
	for _, day := range a.Dates {
		for _, rm := range d.rm {
			cols = append(cols, fmt.Sprintf("%s RM %d", day, rm+1))
		}
		if d.rec {
			cols = append(cols, day+" Receiving")
		}
		if d.ret {
			cols = append(cols, day+" Return")
		}
	}
	for _, rm := range d.rm {
		cols = append(cols, fmt.Sprintf("Total RM %d", rm+1))
	}
	if d.rec {
		cols = append(cols, "Total Receiving")
	}
	if d.ret {
		cols = append(cols, "Total Return")
	}
	for i, h := range cols {
		setStr(f, sheet, colLetter(i), 2, h)
		if err := styleCell(f, sheet, colLetter(i), 2, st.header); err != nil {
			return err
		}
	}

	// putNum menulis angka (0 = dibiarkan kosong) + style format Indonesia.
	putNum := func(col, row int, v float64, style int) error {
		if v != 0 {
			if err := f.SetCellValue(sheet, fmt.Sprintf("%s%d", colLetter(col), row), v); err != nil {
				return err
			}
		}
		return styleCell(f, sheet, colLetter(col), row, style)
	}

	// --- baris item ---
	r := 3
	dataStart := r
	for _, it := range a.Rows {
		if it.total() == 0 && it.RecvTotal == 0 && it.RetTotal == 0 {
			continue // crosstab hanya item yang punya mutasi
		}
		setStr(f, sheet, "A", r, it.Code)
		setStr(f, sheet, "B", r, it.Name)
		setStr(f, sheet, "C", r, it.Uom)
		for c := 0; c < 3; c++ {
			if err := styleCell(f, sheet, colLetter(c), r, st.border); err != nil {
				return err
			}
		}
		ci := 3
		for _, day := range a.Dates {
			v := it.Days[day]
			for _, rm := range d.rm {
				if err := putNum(ci, r, v[rm], st.num); err != nil {
					return err
				}
				ci++
			}
			if d.rec {
				if err := putNum(ci, r, it.Recv[day], st.num); err != nil {
					return err
				}
				ci++
			}
			if d.ret {
				if err := putNum(ci, r, it.Ret[day], st.num); err != nil {
					return err
				}
				ci++
			}
		}
		// Total per item: formula daftar sel harian saat Show Formula aktif.
		totalStartCol := ci
		for range d.rm {
			ci++
		}
		if d.rec {
			ci++
		}
		if d.ret {
			ci++
		}
		if opts.ShowFormula {
			if err := writeItemTotalsFormula(f, sheet, r, totalStartCol, 3, a.Dates, d); err != nil {
				return err
			}
		} else {
			ci = totalStartCol
			for _, rm := range d.rm {
				if err := putNum(ci, r, it.RM[rm], st.boldNum); err != nil {
					return err
				}
				ci++
			}
			if d.rec {
				if err := putNum(ci, r, it.RecvTotal, st.boldNum); err != nil {
					return err
				}
				ci++
			}
			if d.ret {
				if err := putNum(ci, r, it.RetTotal, st.boldNum); err != nil {
					return err
				}
				ci++
			}
		}
		r++
	}
	lastData := r - 1

	// --- Excel Table (filter dropdown) ---
	if lastData >= dataStart {
		if err := f.AddTable(sheet, &excelize.Table{
			Name:              tableName(sheet),
			Range:             fmt.Sprintf("A2:%s%d", colLetter(nCol-1), lastData),
			StyleName:         "",
			ShowRowStripes:    boolPtr(false),
			ShowColumnStripes: false,
		}); err != nil {
			return err
		}
	}

	// --- TOTAL per hari (rumus SUM saat Show Formula aktif) ---
	r++ // baris kosong
	setStr(f, sheet, "A", r, "TOTAL per hari")
	totalRow := r
	var sums [2]float64
	for _, v := range a.DayRM {
		sums[0] += v[0]
		sums[1] += v[1]
	}
	ci := 3
	for _, day := range a.Dates {
		v := a.DayRM[day]
		for _, rm := range d.rm {
			if err := putNum(ci, r, v[rm], st.boldNum); err != nil {
				return err
			}
			ci++
		}
		if d.rec {
			if err := putNum(ci, r, a.DayRecv[day], st.boldNum); err != nil {
				return err
			}
			ci++
		}
		if d.ret {
			if err := putNum(ci, r, a.DayRet[day], st.boldNum); err != nil {
				return err
			}
			ci++
		}
	}
	var totals []int // kolom total RM + inflow (untuk rumus)
	for _, rm := range d.rm {
		if err := f.SetCellValue(sheet, fmt.Sprintf("%s%d", colLetter(ci), r), sums[rm]); err != nil {
			return err
		}
		totals = append(totals, ci)
		ci++
	}
	if d.rec {
		if err := f.SetCellValue(sheet, fmt.Sprintf("%s%d", colLetter(ci), r), a.RecvTotal); err != nil {
			return err
		}
		totals = append(totals, ci)
		ci++
	}
	if d.ret {
		if err := f.SetCellValue(sheet, fmt.Sprintf("%s%d", colLetter(ci), r), a.RetTotal); err != nil {
			return err
		}
		totals = append(totals, ci)
		ci++
	}
	for c := 0; c < nCol; c++ {
		if err := styleCell(f, sheet, colLetter(c), r, st.boldNum); err != nil {
			return err
		}
	}

	// --- tabel Total per item ---
	tr := r + 2
	heads := []string{"Item Code", "Item Name"}
	for _, rm := range d.rm {
		heads = append(heads, fmt.Sprintf("Issuing RM %d", rm+1),
			fmt.Sprintf("Hari aktif RM %d", rm+1), fmt.Sprintf("Rata²/hari RM %d", rm+1))
	}
	if d.rec {
		heads = append(heads, "Receiving", "Hari receiving", "Rata² receiving/hari")
	}
	if d.ret {
		heads = append(heads, "Return", "Hari return", "Rata² return/hari")
	}
	for i, h := range heads {
		setStr(f, sheet, colLetter(i), tr, h)
		if err := styleCell(f, sheet, colLetter(i), tr, st.header); err != nil {
			return err
		}
	}
	r = tr + 1
	for _, it := range a.Rows {
		setStr(f, sheet, "A", r, it.Code)
		setStr(f, sheet, "B", r, it.Name)
		ci := 2
		writeTriple := func(total float64, days int, avg float64) error {
			for k, v := range []float64{total, float64(days), avg} {
				col := colLetter(ci)
				if err := f.SetCellValue(sheet, fmt.Sprintf("%s%d", col, r), v); err != nil {
					return err
				}
				style := st.num
				if k == 1 {
					style = st.intNum // hari aktif: bilangan bulat
				}
				if err := styleCell(f, sheet, col, r, style); err != nil {
					return err
				}
				ci++
			}
			return nil
		}
		for _, rm := range d.rm {
			if err := writeTriple(it.RM[rm], it.ActiveDays[rm], it.avg(rm)); err != nil {
				return err
			}
		}
		if d.rec {
			if err := writeTriple(it.RecvTotal, it.RecvDays, avgOr0(it.RecvTotal, it.RecvDays)); err != nil {
				return err
			}
		}
		if d.ret {
			if err := writeTriple(it.RetTotal, it.RetDays, avgOr0(it.RetTotal, it.RetDays)); err != nil {
				return err
			}
		}
		r++
	}

	// Show Formula: kolom Total RM / Total Receiving / Total Return di baris
	// TOTAL per hari ditulis sebagai rumus SUM kolom di atasnya.
	if opts.ShowFormula && lastData >= dataStart {
		for _, c := range totals {
			col := colLetter(c)
			formula := fmt.Sprintf("=SUM(%s%d:%s%d)", col, dataStart, col, lastData)
			if err := f.SetCellFormula(sheet, fmt.Sprintf("%s%d", col, totalRow), formula); err != nil {
				return err
			}
		}
	}

	if err := freezeItemCols(f, sheet, nCol); err != nil {
		return err
	}
	return autoFit(f, sheet, nCol, r-1, 60)
}

// writeItemTotalsFormula menulis kolom Total per item di crosstab sebagai
// RUMUS penjumlahan sel harian yang bersangkutan, jadi terlihat angka itu
// berasal dari tanggal mana saja.
func writeItemTotalsFormula(f *excelize.File, sheet string, row, startCol, firstDayCol int,
	dates []string, d dayCols) error {
	// Posisi kolom per tanggal untuk tiap kelompok (RM / Receiving / Return).
	offsets := make([]int, 0, len(d.rm)+2)
	for i := range d.rm {
		offsets = append(offsets, i)
	}
	if d.rec {
		offsets = append(offsets, len(d.rm))
	}
	if d.ret {
		offsets = append(offsets, len(d.rm)+btoi(d.rec))
	}
	per := d.perDay()
	for k := range offsets {
		var parts []string
		for i := range dates {
			col := firstDayCol + i*per + offsets[k]
			parts = append(parts, fmt.Sprintf("%s%d", colLetter(col), row))
		}
		formula := "=" + strings.Join(parts, "+")
		if len(parts) == 0 {
			continue
		}
		col := startCol + k
		if err := f.SetCellFormula(sheet, fmt.Sprintf("%s%d", colLetter(col), row), formula); err != nil {
			return err
		}
	}
	return nil
}

// tableName nama Excel Table unik per sheet (huruf/angka/underscore saja).
func tableName(sheet string) string {
	var b strings.Builder
	b.WriteString("Tbl")
	for _, r := range sheet {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

// ---- Sheet "Rangkuman" (3 sheet terpisah) ----

// writeSummarySheet menulis SATU sheet rangkuman: Saldo Awal, issuing, hari
// aktif, rata²/hari per RM, baris TOTAL di atas data. Kolom A..C dibekukan.
func writeSummarySheet(f *excelize.File, rep *importer.Report, a *agg, st styles, b blokRM, opts Options) error {
	sheet := b.nama
	withRecv, withRet := recvOn(opts), retOn(opts)
	nCol := 4 + 3*len(b.rm)
	if len(b.rm) == 2 {
		nCol++ // Total Issuing
	}
	if withRecv {
		nCol += 3 // Receiving | Hari receiving | Rata² receiving/hari
	}
	if withRet {
		nCol += 3 // Return | Hari return | Rata² return/hari
	}

	setStr(f, sheet, "A", 1, b.judul)
	if err := styleCell(f, sheet, "A", 1, st.title); err != nil {
		return err
	}

	heads := []string{"Item Code", "Item Name", "Uom", "Saldo Awal"}
	for _, rm := range b.rm {
		heads = append(heads,
			fmt.Sprintf("RM %d: Issuing", rm+1),
			fmt.Sprintf("RM %d: Hari Aktif", rm+1),
			fmt.Sprintf("RM %d: Rata²/Hari", rm+1))
	}
	if len(b.rm) == 2 {
		heads = append(heads, "Total Issuing")
	}
	if withRecv {
		heads = append(heads, "Receiving", "Hari Receiving", "Rata² Receiving/Hari")
	}
	if withRet {
		heads = append(heads, "Return", "Hari Return", "Rata² Return/Hari")
	}
	for i, h := range heads {
		setStr(f, sheet, colLetter(i), 2, h)
		if err := styleCell(f, sheet, colLetter(i), 2, st.header); err != nil {
			return err
		}
	}

	// --- baris TOTAL ---
	var tBeg float64
	var tRM [2]float64
	for _, it := range a.Rows {
		tBeg += it.BegBal
		tRM[0] += it.RM[0]
		tRM[1] += it.RM[1]
	}
	setStr(f, sheet, "A", 3, "TOTAL")
	vals := map[int]float64{3: tBeg}
	var sumCols []int // kolom yang layak dijadikan rumus SUM
	ci := 4
	for _, rm := range b.rm {
		vals[ci] = tRM[rm]
		sumCols = append(sumCols, ci)
		vals[ci+1] = float64(a.Active[rm])
		vals[ci+2] = avgOr0(tRM[rm], a.Active[rm])
		ci += 3
	}
	if len(b.rm) == 2 {
		vals[ci] = tRM[0] + tRM[1]
		sumCols = append(sumCols, ci)
		ci++
	}
	if withRecv {
		rd := activeDaysOf(a.DayRecv)
		vals[ci] = a.RecvTotal
		sumCols = append(sumCols, ci)
		vals[ci+1] = float64(rd)
		vals[ci+2] = avgOr0(a.RecvTotal, rd)
		ci += 3
	}
	if withRet {
		td := activeDaysOf(a.DayRet)
		vals[ci] = a.RetTotal
		sumCols = append(sumCols, ci)
		vals[ci+1] = float64(td)
		vals[ci+2] = avgOr0(a.RetTotal, td)
		ci += 3
	}
	for c := 0; c < nCol; c++ {
		if v, ok := vals[c]; ok {
			if err := f.SetCellValue(sheet, fmt.Sprintf("%s%d", colLetter(c), 3), v); err != nil {
				return err
			}
		}
		if err := styleCell(f, sheet, colLetter(c), 3, st.boldNum); err != nil {
			return err
		}
	}

	// --- baris item ---
	r := 4
	for _, it := range a.Rows {
		setStr(f, sheet, "A", r, it.Code)
		setStr(f, sheet, "B", r, it.Name)
		setStr(f, sheet, "C", r, it.Uom)
		if err := f.SetCellValue(sheet, fmt.Sprintf("D%d", r), it.BegBal); err != nil {
			return err
		}
		for c := 0; c < 4; c++ {
			if err := styleCell(f, sheet, colLetter(c), r, st.num); err != nil {
				return err
			}
		}
		ci := 4
		for _, rm := range b.rm {
			for k, v := range []float64{it.RM[rm], float64(it.ActiveDays[rm]), it.avg(rm)} {
				col := colLetter(ci)
				if err := f.SetCellValue(sheet, fmt.Sprintf("%s%d", col, r), v); err != nil {
					return err
				}
				style := st.num
				if k == 1 {
					style = st.border
				}
				if err := styleCell(f, sheet, col, r, style); err != nil {
					return err
				}
				ci++
			}
		}
		if len(b.rm) == 2 {
			col := colLetter(ci)
			if err := f.SetCellValue(sheet, fmt.Sprintf("%s%d", col, r), it.total()); err != nil {
				return err
			}
			if err := styleCell(f, sheet, col, r, st.num); err != nil {
				return err
			}
			ci++
		}
		if withRecv {
			for k, v := range []float64{it.RecvTotal, float64(it.RecvDays), avgOr0(it.RecvTotal, it.RecvDays)} {
				col := colLetter(ci)
				if err := f.SetCellValue(sheet, fmt.Sprintf("%s%d", col, r), v); err != nil {
					return err
				}
				style := st.num
				if k == 1 {
					style = st.intNum
				}
				if err := styleCell(f, sheet, col, r, style); err != nil {
					return err
				}
				ci++
			}
		}
		if withRet {
			for k, v := range []float64{it.RetTotal, float64(it.RetDays), avgOr0(it.RetTotal, it.RetDays)} {
				col := colLetter(ci)
				if err := f.SetCellValue(sheet, fmt.Sprintf("%s%d", col, r), v); err != nil {
					return err
				}
				style := st.num
				if k == 1 {
					style = st.intNum
				}
				if err := styleCell(f, sheet, col, r, style); err != nil {
					return err
				}
				ci++
			}
		}
		r++
	}

	// Show Formula: baris TOTAL jadi rumus SUM seluruh baris item di atasnya.
	if opts.ShowFormula && r > 4 {
		for _, c := range sumCols {
			col := colLetter(c)
			if err := f.SetCellFormula(sheet, fmt.Sprintf("%s3", col),
				fmt.Sprintf("=SUM(%s4:%s%d)", col, col, r-1)); err != nil {
				return err
			}
		}
	}

	if err := freezeItemCols(f, sheet, nCol); err != nil {
		return err
	}
	return autoFit(f, sheet, nCol, r-1, 60)
}

// avgOr0 pembagian aman.
func avgOr0(total float64, days int) float64 {
	if days == 0 {
		return 0
	}
	return total / float64(days)
}

// btoi = 1 bila b true, 0 bila false (dipakai menghitung jumlah kolom).
func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// activeDaysOf = jumlah tanggal yang punya nilai bukan nol di peta harian.
func activeDaysOf(m map[string]float64) int {
	n := 0
	for _, v := range m {
		if v != 0 {
			n++
		}
	}
	return n
}

// autoFitSheet lebar kolom autofit untuk sheet blok item (Global / RM 1 / RM 2):
// ukur hanya baris preamble + header + sampai 200 baris data agar cepat.
// Baris petunjuk (teks panjang di kolom A) dilewati supaya tidak membuat
// kolom Item Code selebar kalimat.
func autoFitSheet(f *excelize.File, sheet string, lastCol, maxRow, maxWidth int) error {
	widths := make(map[int]int)
	for r := 1; r <= maxRow; r++ {
		if v, _ := f.GetCellValue(sheet, fmt.Sprintf("A%d", r)); strings.HasPrefix(v, "Petunjuk:") {
			continue
		}
		for c := 0; c < lastCol; c++ {
			v, err := f.GetCellValue(sheet, fmt.Sprintf("%s%d", colLetter(c), r))
			if err != nil || v == "" {
				continue
			}
			if n := displayLen(v); n > widths[c] {
				widths[c] = n
			}
		}
	}
	for c := 0; c < lastCol; c++ {
		w := widths[c] + 3
		if w < 10 {
			w = 10
		}
		if w > maxWidth {
			w = maxWidth
		}
		col := colLetter(c)
		if err := f.SetColWidth(sheet, col, col, float64(w)); err != nil {
			return err
		}
	}
	return nil
}
