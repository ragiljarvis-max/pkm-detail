# HANDOFF — pkm-detail v0.4.0 (saldo baris + Excel Table filter + opsi ADZPH)

Project `~/projects/pkm-detail`, versi sekarang v0.3.0. WAJIB version bump ke **v0.4.0**
(update `version.go` AppVersion; build.sh ikut). Jangan hapus folder `bin/V0.1.x–V0.3.x`.

File yang diubah: `exporter/exporter.go`, `server.go` (handleExport), `web/js/app.js` (+css).
Endpoint `/api/v1/export` tetap POST JSON, tapi body ditambah field opsional.

## KONTEKS (sudah diverifikasi, jangan diagnosa ulang)
- Import `excel/PKM-DETAIL.xlsx` → 250 item unik / 301 grup.
- `importer.Columns` (16, urutan asli file / urutan IMPORT):
  `Item Code, Item Name, Sub Io, Location, Lot Number, Uom, Beg. Balance, Gross Qty Received,
  Qty Received, Qty Issuing, Transaction Date, Transaction Number, End Balance,
  Vendor / Reference, Ref OU, Ref IO`
- `Trans.Cells` = 16 string (indeks 0..15) sesuai urutan di atas. `Trans.RefIO = Cells[15]`.
- Transaction Number = `Cells[11]`. Contoh nilai: `OPM-PRODFULHM-261102-000017`,
  `ADZPH-261113-000008`. Item pertama (RMB.BODY0000.AFAL): 109 transaksi = 15 ADZPH + 94 non-ADZPH.
- `Item.BegBal` (saldo awal, contoh `"2,754,783.587662"`), `Item.EndBal` (saldo akhir,
  contoh `"1,866,554.141663"`). Parse angka ber-koma via `importer.ParseNum`.
- Saat ini (v0.3.0) `writeBlock` menghasilkan 10 kolom dgn urutan BERBEDA dari import
  (Transaction Date dulu) + kolom Beg/End Balance + baris saldo. SEMUA itu diubah di bawah.

## PERUBAHAN 1 — Kolom export = urutan IMPORT, buang kolom Beg/End Balance
Owner: "kolom export jangan berantakan atau beda susunannya dari import" + "kolom beginning &
end balance buang aja".
→ Table transaksi memakai kolom dgn URUTAN PERSIS seperti `importer.Columns`, TAPI TANPA
  `Beg. Balance` (idx 6) dan `End Balance` (idx 12). Hasilnya 14 kolom, urutan:
```
A Item Code        (Cells[0])
B Item Name        (Cells[1])
C Sub Io           (Cells[2])
D Location         (Cells[3])
E Lot Number       (Cells[4])
F Uom              (Cells[5])
G Gross Qty Received (Cells[7])   [angka]
H Qty Received     (Cells[8])     [angka]
I Qty Issuing      (Cells[9])     [angka]
J Transaction Date (Cells[10])
K Transaction Number (Cells[11])
L Vendor / Reference (Cells[13])
M Ref OU           (Cells[14])
N Ref IO           (Cells[15])
```
Definisikan array baru mis. `txCols = []int{0,1,2,3,4,5,7,8,9,10,11,13,14,15}` dan pakai
`importer.Columns[idx]` untuk label header tiap kolom. `blockCols` → 14. Hapus pakai
`txHeader`/`txIdx`/`txNumeric` lama, ganti sesuai mapping di atas. Kolom angka (G,H,I) ditulis
sebagai number; lainnya string.

## PERUBAHAN 2 — Saldo Awal & Saldo Akhir jadi BARIS (posisi persis)
Owner: "saldo awal harusnya row pertama tepat dibawah header table", "saldo akhir juga di
baris akhir tiap table, saldo akhir itu bukan total Qty issuing ya, beda row".

Tata letak BLOK per item (urutan baris persis):
```
r+0  BARIS INFO ITEM : A..F = Item Code|Item Name|Sub Io|Location|Lot Number|Uom (nilai).
                       Merge A:F (atau A:N). Bold + fill abu (itemHeaderStyle). Border tiap cell.
r+1  TABLE HEADER    : 14 label kolom (Perubahan 1). Style headerStyle.
                       >>> Ini baris pertama dari EXCEL TABLE (lihat Perubahan 3).
r+2  SALDO AWAL      : A = "Saldo Awal" (merge A:F, itemHeaderStyle).
                       H (kolom Qty Received) = ParseNum(it.BegBal). Kolom lain kosong.
                       >>> INI BARIS DATA PERTAMA, tepat di bawah header table.
r+3.. BARIS TRANSAKSI: baris transaksi item (urut Ref IO abjad stabil), 14 kolom.
                       outlineLevel=1 (grouping collapsible — JANGAN ubah).
terakhir SALDO AKHIR : A = "Saldo Akhir" (merge A:F, itemHeaderStyle).
                       H = ParseNum(it.EndBal).  <<< BUKAN total Qty Issuing!
                       Kolom lain kosong. outlineLevel=1 (ikut grup). JANGAN pakai QtyIn/OutTotal.
```
CATATAN posisi nilai saldo: taruh nilai Saldo Awal & Saldo Akhir di kolom **H (Qty Received)**.
Konsisten keduanya di H. (Bukan di G, bukan di J.)

## PERUBAHAN 3 — AutoFilter per table = Excel Table (ListObject)
Owner: "auto filter tables kok belum ada ya di hasil export excel?"
Masalah: `f.AutoFilter()` excelize hanya 1 per sheet (menimpa) → filter hanya aktif di blok
terakhir. Solusi benar: jadikan tiap blok transaksi sebuah **Excel Table (ListObject)** — tiap
table punya dropdown filter sendiri yang independen.

- HAPUS pemanggilan `f.AutoFilter(...)` yang lama.
- Gunakan `f.AddTable(sheet, &excelize.Table{ ... })` untuk rentang
  `[baris TABLE HEADER .. baris transaksi TERAKHIR]` × kolom A..N (14 kolom).
  PENTING: rentang table HANYA header + baris transaksi — JANGAN menyertakan baris
  Saldo Awal / Saldo Akhir / baris info item (agar filter tidak mengubah posisi saldo).
- `Table.Name` WAJIB unik per blok & memenuhi aturan nama Excel table: diawali huruf,
  TANPA spasi / karakter aneh. Buat dari Item Code yang disanitasi + indeks blok, mis.
  `fmt.Sprintf("T%d_%s", blockIndex, sanitize(code))` dan pastikan unik (tambah counter
  kalau perlu). `Table.Range` = `fmt.Sprintf("A%d:N%d", headerRow, lastTxRow)`.
  Style table: pilih yang netral/none agar tidak menimpa border kustom
  (`TableStyleInfo` ShowRowStripes=false atau style "None") — border thin kustom tetap.
- Verifikasi grouping outline TETAP utuh setelah AddTable (outlineLevel=1 & outlinePr
  summaryBelow=true). AddTable tidak boleh menghapus sheetPr outline.

## PERUBAHAN 4 — Opsi buang/ikutkan transaksi "ADZPH" (default: DIBUANG)
Owner: "saya juga harus punya opsi untuk transaction number yang contains ADZPH apakah
dibuang atau diikutkan, defaultnya dibuang, checkbox saat export aja".

Backend:
- `server.go handleExport`: body JSON tambah field `ExcludeADZPH *bool` (pointer agar tahu
  "tidak dikirim" vs "false"). Default (null / tidak dikirim) = TRUE = buang ADZPH.
- Teruskan ke `exporter.Build/Serve` sebagai parameter (ubah signature, mis.
  `Build(rep, items, excludeADZPH bool)` dan `Serve(w, rep, items, base, excludeADZPH bool)`).
- Di `writeBlock`, saat iterasi transaksi: jika `excludeADZPH` true DAN
  `strings.Contains(t.Cells[11], "ADZPH")` → LEWATI baris itu (tidak ditulis).
- Jika semua transaksi item terbuang (sisa 0), tetap tulis blok: info item + header table +
  Saldo Awal + Saldo Akhir, tanpa baris transaksi (table range 1 baris data = baris Saldo Awal,
  atau sesuaikan; yang penting tidak error dan tidak korup).

Frontend (`web/js/app.js`):
- Di area tombol/panel Export, tambah CHECKBOX berlabel jelas (Indonesia), mis.
  "Buang transaksi ADZPH" yang **DEFAULT NYA CENTANG** (= buang).
- Saat klik Export, kirim field `excludeADZPH` = (checkbox tercentang ? true : false)
  di body POST `/api/v1/export`.
- Checkbox TIDAK boleh mengubah `state.selected` (item terpilih).

## YANG TIDAK BOLEH BERUBAH
- 18 baris preamble (judul + filter) di paling atas, 1× per sheet.
- Warna `argbBlack = "000000"`; `cleanMark` tanpa trimSpace (spasi label filter utuh).
- Sort Ref IO abjad stabil per blok; urutan item = urutan asli file.
- Grouping outline (collapse) di baris transaksi + Saldo Akhir + outlinePr summaryBelow=true.
- UI collapse/hide per table di web (state.collapsed) — tak berhubungan dgn export.

## VERIFIKASI (lakukan semua, laporkan bukti)
1. `bash build.sh` sukses, guard statis lulus, `-version` cetak v0.4.0, `go vet ./...` bersih.
2. Jalankan server (`--no-window --port 40235`), import excel, export 2 item pertama.
3. Bedah via openpyxl (interpreter `/home/alfamart/.hermes/tools/python-3.14.9+
   202****1021-linux-x64/bin/python3`) dan CETAK bukti:
   - openpyxl bisa membaca file (tidak error stylesheet).
   - Kolom table = 14 kolom urutan import TANPA Beg/End Balance (cetak header baris table).
   - Baris: info item, lalu header table, lalu `Saldo Awal` (nilai di H), lalu transaksi,
     lalu `Saldo Akhir` terakhir (nilai di H = EndBal, BUKAN total Qty Issuing).
   - ADZPH default DIBUANG: hitung baris transaksi yang Transaction Number-nya mengandung
     "ADZPH" = 0 pada export default. Lalu export lagi dgn `excludeADZPH:false` → ADZPH muncul.
   - Excel Table per blok: cek XML `xl/tables/table*.xml` ada (≥ jumlah blok) dan masing-masing
     punya `autoFilter` di dalam table-nya; nama table unik.
   - Grouping utuh: hitung `outlineLevel=1` via XML + `outlinePr summaryBelow="true"`.
   - Border thin keempat sisi pada sampel cell tiap baris blok.
4. UI: pastikan checkbox "Buang transaksi ADZPH" tampil & default centang (bisa dicek via
   Chrome headless + CDP bila perlu; minimal pastikan elemen ada di DOM & terkirim di body).

## LAPORAN AKHIR
File diubah, versi v0.4.0, hasil build, bukti export (kolom urutan import tanpa Beg/End,
posisi baris saldo, ADZPH dibuang/muncul, Excel Table per blok dgn filter, grouping utuh,
border), dan bukti checkbox ADZPH di UI.
