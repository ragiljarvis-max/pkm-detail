# HANDOFF — pkm-detail v0.1.0

Project Go single-binary ala ZIGMA-go. Nama binary/app: `pkm-detail`.
Workspace: `~/projects/pkm-detail/` (sudah ada, berisi `excel/PKM-DETAIL.xlsx`).
Acuan struktural: `~/projects/zigma` (salin pola, jangan salin domain).

## Tujuan
Import Excel ERP "Laporan Detail Item Transaksi" PKM → rapikan → export .xlsx bersih
yang bisa dipilih per item (picker centang).

## Domain (WAJIB paham dulu — baca file excel-nya)
File: `excel/PKM-DETAIL.xlsx`, 2 sheet (`before`, `after`), identik. Pakai SATU sheet saja
sebagai sumber (pilih sheet pertama; abaikan sheet kedua).
- Baris 1–18: header laporan + blok filter. Kolom data mulai baris 19 = header kolom.
- Header kolom (16): `Item Code, Item Name, Sub Io, Location, Lot Number, Uom, Beg. Balance,
  Gross Qty Received, Qty Received, Qty Issuing, Transaction Date, Transaction Number,
  End Balance, Vendor / Reference, Ref OU, Ref IO`
- Baris 20+ = data, DISENSAR per item. Tiap grup: 1 baris header item (kolom A–F terisi,
  kolom G `Beg. Balance` berisi nilai awal), lalu baris-baris transaksi (kolom A–F KOSONG),
  diakhiri baris `Total` (kolom G berisi string "Total", kolom M berisi nilai akhir).
- ~301 grup header, ~250 item unik, data s.d. baris 7983.
- Angka bisa berbentuk string ber-koma ribuan (mis. `"2,754,783.587662"`) ATAU number.
  Tangani dua-duanya. Sel kosong sering berupa string `" "` (spasi) — perlakukan sebagai kosong.

## Transformasi export (inti fitur)
1. **Fill-down**: kolom `Item Code, Item Name, Sub Io, Location, Lot Number, Uom`
   (A–F) diisi turun ke SEMUA baris transaksi dalam grupnya (yang aslinya kosong).
2. **Sort Ref IO alfabetis DI DALAM tiap grup item** (PK1 PK1 … PK2 PK2 … dst).
3. **Urutan item = urutan asli file** (JANGAN ubah urutan grup item).
4. **BUANG** baris `Total`, baris header laporan (1–18), dan baris header kolom (19).
   Output = baris data murni (header kolom baru 1 baris di atas + baris transaksi).

## Format export (keputusan owner)
Excel `.xlsx` RAPI — fill-down penuh + Ref IO terurut + TANPA baris Total/header laporan
(data bersih siap pivot). Header kolom 16 kolom di baris pertama. Freeze baris 1 + autofilter.

## UI (single window native, ala zigma)
- Import Excel (pilih file / drag-drop).
- **Picker item**: daftar semua item (Item Code + Item Name + Sub Io), tiap baris ada
  checkbox. Ada select-all / clear-all + search box. Yang DICENTANG = yang ikut diexport.
- Tampilan data **collapse/expand per item**: klik header grup item → buka/tutup baris
  transaksinya. Header grup tampilkan ringkas (Item Code, nama, jumlah baris, total Qty In/Out).
- Tombol **Export** → unduh `.xlsx` berisi hanya item tercentang, sudah di-transformasi.

## Teknis (salin pola zigma persis)
- Single binary `CGO_ENABLED=0`, aset `web/` di-embed (go:embed). Output `bin/V{VERSION}/`.
- `build.sh` gaya zigma: linux-amd64 statis + windows portable (`-H=windowsgui`), guard
  static/CGO, sha256sums. Nama artefak `pkm-detail_V{VERSION}_*`.
- **Port**: default tetap, 5 digit. Auto-reuse instance hidup (`/healthz` + token);
  port dipakai proses lain → SIGTERM→3s→SIGKILL (unix) / taskkill /T /F (windows), lalu bind.
  Jangan pernah ganti port otomatis. Proses sistem (PID≤4/session0/SYSTEM) JANGAN dibunuh.
- **Window**: `openWindow` pakai stdlib `os/exec`, coba `google-chrome, google-chrome-stable,
  chromium, chromium-browser, microsoft-edge, brave-browser, vivaldi` dengan
  `--app=<url> --window-size=1280,860 --user-data-dir=<data>/browser-profile --no-first-run
  --no-default-browser-check --disable-component-update --disable-background-networking`.
  Lalu xdg-open. Mode `--no-window` = server saja. TANPA dependency webview2.
- **Excel lib**: `github.com/xuri/excelize/v2` (baca + tulis). GOFLAGS offline — modul
  tersedia via GOMODCACHE/GOFLAGS=-mod=mod; salin require minimal dari zigma bila perlu.
  (GOMODCACHE kosong + GOPROXY=off: pastikan dep yang dipakai benar-benar ada di cache
  sebelum commit ke desain; kalau excelize tidak tersedia, beri fallback tapi usahakan ada.)
- Data dir: samping binary / folder OS (salin `paths.go` zigma).
- `--version` cetak versi + build lalu keluar.

## Konvensi WAJIB (aturan delegasi spectre)
- Version bump tiap perubahan: update `version.go` `AppVersion` + `build.sh` VERSION.
- v0.1.0 = versi awal project baru.
- `AppVersionString()` → `pkm-detail v%s`. `AppName = "pkm-detail"`.
- Jangan hapus folder `bin/V<lama>/` — cukup buat `bin/V<baru>/`.
- `go.mod` module path: `github.com/ragiljarvis-max/pkm-detail`.

## Definisi selesai (verification)
- `bash build.sh` sukses; `bin/V0.1.0/pkm-detail_V0.1.0_linux-amd64 -version` cetak v0.1.0.
- Binary statis (guard lulus).
- Jalankan binary → window Chrome --app muncul, UI import+picker+collapse/expand jalan.
- Import `excel/PKM-DETAIL.xlsx` → item terdeteksi (~250), expand grup menampilkan transaksi,
  kolom item TIDAK kosong.
- Centang sebagian item → export → buka file hasil: fill-down penuh, Ref IO terurut abjad
  dalam tiap item, TIDAK ada baris Total, item tercentang saja, urutan item = asli.
