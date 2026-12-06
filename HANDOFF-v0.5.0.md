# HANDOFF — pkm-detail v0.5.0 (baris petunjuk collapse di export)

Project `~/projects/pkm-detail`, versi sekarang v0.4.0. WAJIB version bump ke **v0.5.0**
(update `version.go` AppVersion; build.sh ikut). Jangan hapus folder `bin/V0.1.x–V0.4.x`.

File diubah: HANYA `exporter/exporter.go`. UI & endpoint TIDAK berubah.

## TUJUAN
Owner ingin hasil collapse/expand di Excel "lebih rapi & legal". Grouping outline (tombol
`+`/`−` di margin kiri) sudah berfungsi. Yang kurang: user tidak tahu cara memakainya.
→ Tambah SATU baris petunjuk di sheet export, persis DI BAWAH 18 baris preamble (sebelum
  blok item pertama), memberi tahu cara buka/tutup detail item.

## PERUBAHAN
Di `Build`, SETELAH menulis 18 baris preamble dan SEBELUM blok item pertama:
- Tulis 1 baris petunjuk (mis. di baris 19, lalu 1 baris kosong, lalu blok item mulai baris 21
  seperti sekarang — sesuaikan kursor `row` berjalan agar total offset benar).
- Isi sel A (merge A:N, selebar table 14 kolom) dengan teks Indonesia, mis.:
  `"Petunjuk: klik tombol + / − di margin kiri untuk membuka/menutup detail tiap item."`
- Style: italic + abu-abu (buat 1 style baru `hintStyle` sekali, pakai ulang; warna pakai
  `argbBlack`/abu aRGB sah — JANGAN pakai 6-digit). TANPA border (bukan bagian table).
- Teks TIDAK boleh menggeser posisi 18 baris preamble (tetap baris 1–18) dan blok item
  tetap mulai setelah petunjuk + 1 baris kosong.
- Petunjuk ini HANYA 1× per sheet (bukan per blok).

## YANG TIDAK BOLEH BERUBAH
- 14 kolom urutan import tanpa Beg/End Balance.
- Posisi baris: info item → header table → Saldo Awal (nilai di H) → transaksi → Saldo Akhir (H).
- Excel Table (ListObject) per blok + autoFilter; grouping outline (outlineLevel=1,
  outlinePr summaryBelow=true); border thin; warna argbBlack="000000"; cleanMark; sort Ref IO;
  urutan item; checkbox ADZPH/BPBPH; 18 baris preamble.

## VERIFIKASI (laporkan bukti)
1. `bash build.sh` sukses, guard statis lulus, `-version` cetak v0.5.0, `go vet ./...` bersih.
2. Jalankan server (`--no-window --port 40237`), import excel, export 2 item pertama (default).
3. Bedah via openpyxl (`/home/alfamart/.hermes/tools/python-3.14.9+202****1021-linux-x64/bin/python3`)
   dan CETAK:
   - openpyxl bisa membaca file.
   - 18 baris preamble tetap di baris 1–18 (R2 judul "Laporan Detail Item Transaksi").
   - Baris petunjuk ada (cetak nomor baris + teksnya, mengandung "klik" dan "+").
   - Blok item pertama masih benar: info item, header table 14 kolom, Saldo Awal (H),
     transaksi, Saldo Akhir (H).
   - Grouping utuh: hitung `outlineLevel=1` via XML + `outlinePr summaryBelow="true"`.
   - Excel Table per blok masih ada + autoFilter.
   - Border thin sampel cell blok.
4. Pastikan file TIDAK korup (openpyxl load OK) dan jumlah baris bergeser sesuai (+2: petunjuk
   + baris kosong).

## LAPORAN AKHIR
File diubah, versi v0.5.0, hasil build, dan bukti export (posisi baris petunjuk, preamble
tetap 1–18, blok item benar, grouping + table utuh, border).
