# HANDOFF — pkm-detail v0.3.0 (saldo jadi baris + filter per table)

Project `~/projects/pkm-detail`, versi sekarang v0.2.1. WAJIB version bump ke **v0.3.0**
(update `version.go` AppVersion; build.sh ikut). Jangan hapus `bin/V0.1.x`, `V0.2.x`.

File yang diubah: HANYA `exporter/exporter.go` (fungsi `writeBlock`). UI & endpoint tak berubah.

## LATAR (bug pemahaman saldo)
Owner klarifikasi: SALDO AWAL & SALDO AKHIR itu **BARIS**, bukan kolom baru.
- 1 baris PALING ATAS blok = **Saldo Awal**.
- 1 baris PALING AKHIR blok = **Saldo Akhir**.

Sekarang (salah): `writeBlock` menaruh `"Saldo Awal"`/`"Saldo Akhir"` sebagai KOLOM G & I di
baris header item (array `vals`), dan baris akhir menaruh `Saldo Akhir` di kolom A + nilai di
G/H/J. Itu yang harus diubah.

## TATA LETAK BLOK BARU (per item, urutan baris persis)
Semua blok tetap selebar 10 kolom (A..J), `blockCols = 10`. Border thin keempat sisi pada
SEMUA cell tiap baris (kecuali baris info item yang merge — tetap diberi border per cell).

```
baris r+0  INFO ITEM   : A..F = Item Code | Item Name | Sub Io | Location | Lot Number | Uom
                         (nilai, TANPA "Saldo Awal"/"Saldo Akhir"). Merge A:F. Bold + fill abu
                         (pakai itemHeaderStyle). Kolom G..J kosong tapi tetap diberi border.
baris r+1  SALDO AWAL  : A = "Saldo Awal" (merge A:F, bold+fill abu = itemHeaderStyle),
                         G..J: H (Qty Received) & I (Qty Issuing) KOSONG,
                         J (End Balance) = nilai Beg. Balance awal = ParseNum(it.BegBal).
                         → Nilai saldo awal diletakkan di kolom J (End Balance) karena
                           saldo = posisi akhir; beg = nilai awal utk baris ini.
                         (Kalau lebih natural, taruh nilai di G; pilih SATU dan konsisten —
                          rekomendasi: G = nilai BegBal, H..J kosong.)
baris r+2  HEADER transaksi (10 kolom): txHeader (Transaction Date ... End Balance).
                         Style headerStyle. >>> BERI AUTOFILTER di baris ini (lihat bawah).
baris r+3.. transaksi   : baris transaksi (urut Ref IO abjad stabil), outlineLevel = 1
                         (grouping collapsible — JANGAN diubah).
baris terakhir SALDO AKHIR: A = "Saldo Akhir" (merge A:F, itemHeaderStyle),
                         G = total Qty Received (it.QtyInTotal()),
                         H = total Qty Issuing (it.QtyOutTotal()),
                         J = ParseNum(it.EndBal). I kosong.
                         outlineLevel = 1 (ikut grup, ringkasan di bawah) — JANGAN diubah.
```
Nilai saldo awal: taruh di **kolom G** (kolom "Qty Received" posisinya). Konsisten: Saldo Awal
nilainya di G; Saldo Akhir totalnya di G/H dan EndBal di J.

## FILTER PER TABLE (AUTOFILTER per blok)
Tiap blok punya header transaksi sendiri (beda item). Beri **AutoFilter pada baris header
transaksi tiap blok**, range = baris header s.d. baris transaksi TERAKHIR (SEBELUM baris
Saldo Akhir), kolom A..J.

API excelize v2.11.0 (sudah ada di module cache, JANGAN tambah dep):
```go
func (f *File) AutoFilter(sheet, rangeRef string, opts []AutoFilterOptions) error
```
- Panggil sekali per blok di dalam `writeBlock` setelah semua baris transaksi ditulis,
  mis. `f.AutoFilter(sheet, fmt.Sprintf("A%d:J%d", headerRow, lastTxRow), nil)`.
- WAJIB: AutoFilter TIDAK boleh mengganggu grouping/outline (collapse). Keduanya independen —
  outlineLevel tetap 1 pada baris transaksi + baris Saldo Akhir; `outlinePr summaryBelow=true`
  tetap. Setelah implementasi, VERIFIKASI outline level masih terpasang (baca ulang XML).
- Catatan: Excel hanya mengaktifkan 1 autofilter aktif pada satu waktu, tapi dropdown tampil
  di tiap header blok. Itu yang diminta owner ("filter biar enak"). Cukup pakai AutoFilter
  per blok, JANGAN pakai fitur "Table" (menambah kompleksitas & bisa bentrok style border).

## YANG TIDAK BOLEH BERUBAH
- 18 baris preamble (judul + filter) di paling atas — SUDAH benar, jangan disentuh.
- Warna `argbBlack = "000000"` (fix openpyxl) — jangan ubah.
- `cleanMark` tanpa trimSpace (spasi label filter utuh) — jangan ubah.
- Sort Ref IO abjad stabil per blok; urutan item = urutan asli file.
- `Serve()` signature & endpoint `/api/v1/export` — tak berubah.

## VERIFIKASI (lakukan semua, laporkan bukti)
1. `bash build.sh` sukses, guard statis lulus, `-version` cetak v0.3.0, `go vet ./...` bersih.
2. Jalankan server (`--no-window --port 40232`), import `excel/PKM-DETAIL.xlsx`, export 2 item
   pertama ke `/tmp/export_v030.xlsx`.
3. Bedah dengan python + openpyxl (pakai interpreter
   `/home/alfamart/.hermes/tools/python-3.14.9+202****1021-linux-x64/bin/python3` — yang punya
   openpyxl 3.1.5) dan PASTIKAN + CETAK:
   - openpyxl BISA membaca file (tidak error stylesheet).
   - Blok item pertama: baris info item (merge A:F), lalu baris `Saldo Awal` (A=label, nilai
     di G), lalu header transaksi, lalu transaksi, lalu baris `Saldo Akhir` terakhir
     (A=label, G=total QtyIn, H=total QtyOut, J=EndBal). TIDAK ada lagi kolom "Saldo Awal"/
     "Saldo Akhir" di baris header item.
   - AutoFilter terpasang per blok (cek `ws.auto_filter.ref` — bisa berupa range terakhir;
     cukup buktikan minimal ada autoFilter dan ref-nya mencakup baris header transaksi blok).
   - Grouping utuh: hitung baris `outlineLevel=1` via XML (harus = jumlah baris transaksi +
     baris Saldo Akhir semua blok) dan `outlinePr summaryBelow="true"` masih ada.
   - Border thin keempat sisi pada sampel cell tiap baris blok.
4. UI tidak berubah — tidak perlu dites ulang kecuali ragu.

## LAPORAN AKHIR
File diubah, versi v0.3.0, hasil build, dan bukti export (layout baris saldo + autofilter +
grouping utuh + border).
