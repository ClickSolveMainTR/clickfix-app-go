# TMS-89: Yük ve güvenlik testleri raporu

Issue: #387 (F13.8). Testler: 2026-12-28 ve 29. Kod: `work` dalı (`a902cbc`).

> **Güncelleme (2026-12-29):** testlerden sonra birleşen #485, `backend` içinde `golang.org/x/net` sürümünü 0.65.0'a çıkardı. Bulgu 1 `work` dalında giderildi (sürüm kontrolüyle; tarama yeniden koşturulmadı). `main` ve canlı için geçerliliğini koruyor.

## 1. Özet

| İş | Durum | Sonuç |
| --- | --- | --- |
| Yük testi, 500 kullanıcı (socket, liste, arama) | Yapıldı | Hedeflerin tümü karşılandı |
| Bağımlılık taraması (JavaScript, Go, Rust) | Yapıldı | Güncellenmesi gereken paketler var |
| Sızma testi kontrol listesi | Yazıldı, ilk tur denendi | Yetki ve organizasyon ayrımı maddeleri geçti; 4 madde kaldı, 1 kısmen, 2 denenmedi |

Bu işte uygulama kodu değiştirilmedi ve hiçbir bağımlılık güncellenmedi. Bulunan sorunlar ve öneriler bu dosyadadır.

## 2. Bulunan sorunlar ve öneriler

Öncelik, etki ve erişilebilirliğe göre bu raporu hazırlayanın değerlendirmesidir.

| # | Öncelik | Bulgu | Öneri | Kaynak |
| --- | --- | --- | --- | --- |
| 1 | Yüksek | `backend`: `golang.org/x/net` 0.62.0 için bilinen açık (GO-2026-7051, CVE-2026-97044); `govulncheck` açıklı işleve erişildiğini bildirdi. **`work`'te giderildi (#485, 0.65.0); `main`'de sürüyor** | `work` → `main` geçişi geciktirilmesin; canlıdaki sürüm doğrulansın | 4.3 |
| 2 | Orta | Tek IP'den çok sayıda adrese aynı parolayı denemek sınırlanmıyor | IP başına toplam giriş sınırı (CF-153 takip maddesi 1) | A7 |
| 3 | Orta | Herkese açık yorum ve oy uçlarında hız sınırı yok | Hız sınırı ekle (CF-153 takip maddeleri 2 ve 3) | G6 |
| 4 | Orta | `work` → `main` geçişinde CI `security` işinin düşmesi beklenir (`gosec`, 4 yanlış alarm) | İlgili satırlara gerekçeli `// #nosec G115` | 4.4 |
| 5 | Orta | Web arayüzünde script CSP'si yok | Nonce ile `script-src` (CF-153 takip maddesi 4) | G4 |
| 6 | Düşük | Kullanılmış refresh token yeniden denenince oturumun yeni token'ı geçerli kalıyor | Yeniden kullanımda oturumun tüm token'larını iptal et | A3 |
| 7 | Düşük | `frontend`: `next` 16.4.3 için 7 orta seviye uyarı | 16.4.5 veya üstü | 4.1 |
| 8 | Düşük | `cross-spawn` critical (geliştirme ve derleme araçlarından) | 7.1.1 veya üstüne sabitle (`overrides`) | 4.1 |
| 9 | Düşük | `mobile`: derleme araçlarında high bulgular | `npm audit fix`, derleme doğrulamasıyla ayrı iş | 4.1 |
| 10 | Düşük | `desktop/sidecar`: `klauspost/compress` (8.7) | Güncelle | 4.2 |
| 11 | Düşük | API'ye doğrudan erişilirse `X-Forwarded-For` ile giriş sınırı aşılıyor | API dışarı açılmasın; açılacaksa güvenilen proxy listesi | A6 |
| 12 | Süreç | CI `security` işi `work` PR'larında çalışmıyor; `mobile` ve `desktop` hiç taranmıyor | Taramaya eklenmeleri değerlendirilsin | |

## 3. Yük testi

Senaryolar ve çalıştırma: [deploy/loadtest/README.md](../../deploy/loadtest/README.md).

### 3.1 Ortam, veri ve yöntem

- GitHub Codespaces, 4 CPU / 16 GB. `compose.prod.yml` servisleri, ayrı test veritabanı. Yük üreteci (k6) **aynı makinede**.
- İstekler Go API'ye ve Centrifugo'ya doğrudan gider; Next.js (BFF) ve Traefik ölçülmedi. ClamAV kapalı.
- 500 hesap, 20 proje, 10.011 görev, 4.004 kanal mesajı, 2.000 talep.
- Her koşu: 2 dk yükselme, 3 dk yük; her sanal kullanıcının kendi hesabı var. Önce kısa bir ısınma koşusu yapıldı.
- Hedefler CF-131 eşikleri. Issue ayrıca sayı vermiyor.

| Senaryo | Kullanıcı davranışı |
| --- | --- |
| Liste | 3-10 saniyede bir proje, görev, görev detayı, yorum, mesaj veya talep listesi |
| Arama | 3-10 saniyede bir Cmd+K araması |
| Socket | Açık bağlantı ve dört kanal aboneliği; 20 yazıcı 5 saniyede bir mesaj atar veya görev taşır |
| Karma | Socket açıkken 10-30 saniyede bir liste veya arama (**asıl sonuç**) |

### 3.2 Sonuç (500 kullanıcı, karma koşu)

| Ölçüm | Hedef | Sonuç |
| --- | --- | --- |
| Eş zamanlı socket | 500 | 520 (500 okuyucu + 20 yazıcı) |
| Liste p95 | < 500 ms | 20 ms (p99 123 ms) |
| Arama p95 | < 400 ms | 52 ms (p99 283 ms) |
| Canlı olay teslimi p95 | < 1 sn | 702 ms (p99 732 ms), 700/700 teslim |
| HTTP hata oranı | < %1 | %0 (19.988 istek, ortalama 67/sn) |
| Check başarısı | > %99 | %100 (19.466 kontrol) |

Teslim süresi, yazma isteğinin başından olayın yazarın socket'ine gelmesine kadardır; yalnız 20 yazıcıda ölçülür.

### 3.3 Kademeler

p95, ms. Bütün koşularda hata %0 ve check %100.

| Senaryo | Ölçüm | 50 | 100 | 250 | 500 |
| --- | --- | --- | --- | --- | --- |
| Liste | liste | 11 | 11 | 12 | 14 |
| Arama | arama | 27 | 28 | 37 | 146 |
| Socket | teslim | 735 | 675 | 659 | 666 |
| Karma | liste | 45 | 30 | 20 | 20 |
| Karma | arama | 42 | 50 | 41 | 52 |
| Karma | teslim | 665 | 650 | 732 | 702 |

500 kullanıcıda yalnız liste koşusu saniyede 117, yalnız arama koşusu saniyede 64 istek üretti.

### 3.4 Kaynak kullanımı

En yüksek değerler; %100 bir çekirdektir, makinede 4 çekirdek var.

| 500 kullanıcı | backend | postgres | meilisearch | centrifugo | DB bağlantısı (aktif / açık) |
| --- | --- | --- | --- | --- | --- |
| Liste | 101 | 77 | 4 | 26 | 3 / 30 |
| Arama | 152 | 55 | 135 | 29 | 4 / 29 |
| Socket | 72 | 49 | 11 | 28 | 2 / 40 |
| Karma | 82 | 64 | 26 | 32 | 3 / 40 |

500 ms'yi aşan SQL sorgusu ve backend `ERROR` kaydı görülmedi. Outbox'ta bekleyen olay en fazla 77 oldu ve birikmedi.

### 3.5 Gözlemler ve sınırlar

- **Yük altında ilk sınır arama olur:** 250'den 500 kullanıcıya arama p95 37 ms'den 146 ms'ye çıktı; en çok CPU'yu `backend` ve `meilisearch` kullandı. Hedefin altında.
- **Soğuk ortamda ilk istekler yavaş olabilir:** ortam yeni açıldığında 1 kullanıcıyla liste p95 778 ms, arama p95 2,3 sn ölçüldü. Isınmadan sonra ve yalnız backend yeniden başlatıldığında tekrar etmedi. Neden doğrulanmadı.
- Karma koşuda seyrek uç değerler 2,3 saniyeye kadar çıktı.
- Sonuç canlı sunucunun kapasitesini **kanıtlamaz** (donanım, veri hacmi, ağ, Next.js ve Traefik farklı).
- Ölçülmeyenler: uzun süreli davranış, yoğun yazma, dosya yükleme, herkesin aynı anda yeniden bağlanması.

## 4. Bağımlılık taraması

### 4.1 JavaScript

`pnpm audit` uyarı, `npm audit` paket sayar.

| Paket | Critical | High | Moderate | Low |
| --- | --- | --- | --- | --- |
| `frontend` (tümü) | 1 | 3 | 10 | 3 |
| `frontend` (`--prod`) | 0 | 1 | 10 | 3 |
| `mobile` (`--omit=dev` ile aynı) | 1 | 5 | 5 | 2 |
| `desktop` | 1 | 2 | 2 | 1 |
| `sdks` | 0 | 0 | 1 | 2 |
| kök | 0 | 0 | 0 | 0 |

**`frontend`**

| Paket | Önem | Nereden | Erişilebilirlik | Öneri |
| --- | --- | --- | --- | --- |
| `cross-spawn` 7.0.6 | critical + 2 high | `eslint` | Üretime girmez; geliştirici makinesi ve CI'ı ilgilendirir | `>=7.1.1` |
| `es-toolkit` 1.50.0 | high | `recharts` | Uygulama kodu açıklı `template` işlevini çağırmıyor; `recharts`'ın içeride çağırıp çağırmadığı doğrulanmadı | `>=1.53.1` |
| `next` 16.4.3 | 7 moderate | doğrudan | `use cache`, `cacheComponents`, edge runtime kullanımı bulunmadı. GHSA-pc58-hwjq-p385 geçerli olabilir; doğrulanmadı | `>=16.4.5` |
| `protobufjs` 7.6.5 | moderate | `centrifuge` | Kod JSON girişini kullanıyor, protobuf değil | `>=7.6.6` |
| `semver` 6.3.1, 7.8.5 | moderate | derleme araçları, `sharp` | Sürüm aralıkları kullanıcı girdisi değil | `>=6.3.2`, `>=7.8.6` |

**`mobile`**

| Paket | Önem | Not | Öneri |
| --- | --- | --- | --- |
| `cross-spawn` | critical | Derleme araçlarından | `npm audit fix` |
| `ws` | high | Uygulamada mı yalnız geliştirme sunucusunda mı kullanıldığı doğrulanmadı | `npm audit fix` |
| `@expo/cli`, `zod` | high | Uygulama kodu `zod` kullanmıyor; Expo aracından gelir | `npm audit fix` |
| `css-select`, `domutils`, `css-what`, `react-native-svg`, `lucide-react-native` | high / moderate | Hazır düzeltme yok; ikonlar uygulamanın kendi SVG'leri, etki düşük görünüyor | `react-native-svg` yeni sürümünü izle |
| `semver`, `terser` | moderate | Derleme araçları | `npm audit fix` |

**`desktop` ve `sdks`:** `desktop`'ta `cross-spawn` ve `minimatch` (yalnız geliştirme); `sdks`'te `terser`.

### 4.2 `desktop` Rust ve Go (`osv-scanner`)

`osv-scanner` yalnız sürüm eşleştirir; açıklı işlevin çağrılıp çağrılmadığına bakmaz.

| Kilit dosyası | Bulgu | 7.0 ve üstü |
| --- | --- | --- |
| `desktop/Cargo.lock` | 17 | yok (en yüksekler: `cookie` 6.5, `glib` 6.9, `zbus` 5.5) |
| `desktop/sidecar/go.mod` | 13 | `klauspost/compress` 1.19.2 (8.7) |
| `desktop/spikes/*` | deneme kodu | `pion/dtls` 3.1.8 (9.1), `klauspost/compress` |

Öneri: `sidecar`'da `klauspost/compress` ve `golang.org/x/net` (`desktop` modülü, #485'te değişmedi) güncellensin; `spikes` kullanılmıyorsa taramadan çıkarılsın.

### 4.3 Go: `govulncheck` (Go 1.26.12)

| Modül | Sonuç |
| --- | --- |
| `sdks/go` | Açık bulunmadı |
| `backend` | 1 erişilebilir açık: GO-2026-7051, `golang.org/x/net` 0.62.0. `work`'te #485 ile 0.65.0'a çıktı; `main`'de 0.62.0; canlıdaki sürüm doğrulanmadı |

### 4.4 Go: `gosec` (high)

`sdks/go` bulgusuz. `backend`'de 4 adet G115 (tamsayı taşması); değerler sınırlı olduğu için yanlış alarm:

| Dosya | Sınır |
| --- | --- |
| `modules/attachments/usecase/clamav.go:76` | `clamAVChunkSize` |
| `modules/work/usecase/config.go:383` | `maxConfigItems` |
| `demoseed/seed.go:454` | sabit kısa liste |
| `demoseed/config.go:58` | sabit kısa liste |

Satırlarda `//nolint:gosec` var; `golangci-lint` bunu dikkate alıyor, CI'daki ayrı `gosec` komutu almıyor. Bu satırlar `main`'de yok; CI'da denenmedi.

## 5. Sızma testi kontrol listesi

Denemeler yalnız gerçek veri içermeyen test ortamına karşı yapıldı; canlı veya paylaşılan ortama karşı yapılmaz. Yöntem: **istek** (çalışan API'ye), **kod** (yalnız inceleme). Her "reddedildi" sonucunun yanında izinli bir kullanıcının aynı kaynağa erişebildiği de denendi.

### 5.1 Kimlik doğrulama ve oturum

| # | Kontrol | Yöntem | Sonuç | Kanıt |
| --- | --- | --- | --- | --- |
| A1 | Token'sız istek reddedilir | istek | geçti | proje, arama, kanal, denetim: `401` |
| A2 | `alg=none` ve bozuk imzalı JWT reddedilir | istek | geçti | `401` |
| A3 | Kullanılmış refresh token yeniden kullanılamaz | istek | geçti | eski token `401`; yenisi geçerli kalıyor (bulgu 6) |
| A4 | Çıkıştan sonra oturum yenilenemez | istek | geçti | refresh `401`; access token süresi dolana kadar geçerli (15 dk, tasarım) |
| A5 | Aynı adrese yanlış parola sınırlı | istek | geçti | 11. denemede `429` |
| A6 | `X-Forwarded-For` ile sınır aşılamaz | istek, kod | kısmen | API'ye doğrudan istekte aşılıyor. Canlıda başlığı BFF yazar (`lib/server/upstream.ts`). Traefik arkasında denenmedi |
| A7 | Tek IP'den çok adrese aynı parola sınırlı | istek | **kaldı** | 40 adres, `429` yok |
| A8 | Açık kayıt varsayılan olarak kapalı | istek | geçti | `403` |

### 5.2 Organizasyon izolasyonu ve İş Yönetimi yetkileri

| # | Kontrol | Yöntem | Sonuç | Kanıt |
| --- | --- | --- | --- | --- |
| B1 | Başka organizasyon, kaynağın uuid'siyle erişemez | istek | geçti | proje, görev, yorum, ek, üye, talep; okuma ve yazma `404` |
| B2 | Başka organizasyon, hedefin `X-Organization` başlığıyla erişemez | istek | geçti | `403` |
| C1 | Üye olmayan, `private` projeyi göremez ve yazamaz | istek | geçti | `404` |
| C2 | Yalnız izleyici olan yazamaz | istek | geçti | okuma `200`, yazma `403` |
| C3 | Editör kendini yönetici yapamaz | istek | geçti | `403` |
| C4 | Temsilci denetim kaydını okuyamaz, dışa aktaramaz | istek | geçti | `403` |
| C5 | Üye olmayan kanal mesajı okuyamaz, yazamaz | istek | geçti | `404` |

### 5.3 Canlı bağlantı ve arama

| # | Kontrol | Yöntem | Sonuç | Kanıt |
| --- | --- | --- | --- | --- |
| D1 | Yetkisiz kanal için abonelik token'ı verilmez | istek | geçti | `403` |
| D2 | Başka organizasyon, hedefin kanallarına token alamaz | istek | geçti | `403` |
| D3 | Token'sız abonelik reddedilir | istek | geçti | Centrifugo hata `103` |
| D4 | Yetkisi alınan kullanıcının açık aboneliği kesilir | | denenmedi | |
| E1 | Yetkisiz kullanıcı `private` görevi aramada görmez | istek | geçti | üye buluyor, üye olmayan bulmuyor |
| E2 | Başka organizasyon arama sonucu alamaz | istek | geçti | sonuç yok; hedef başlıkla `403` |

### 5.4 Dosya yükleme

| # | Kontrol | Yöntem | Sonuç | Kanıt |
| --- | --- | --- | --- | --- |
| F1 | Tarayıcıda script çalıştırabilecek dosya çalışmaz | istek | geçti | `.html` `415`; `.svg` `text/plain` olarak, `nosniff` ve `CSP: sandbox` ile sunuluyor |
| F2 | Başka organizasyon indirme linki alamaz | istek | geçti | `404` |
| F3 | İmzası bozulan indirme linki çalışmaz | istek | geçti | `404` |
| F4 | Boyut sınırı uygulanır | istek | geçti | 27 MiB `413` |
| F5 | Zararlı dosya taraması (ClamAV) | | denenmedi | test ortamında kapalı |

### 5.5 Başlıklar, CORS, sırlar, herkese açık uçlar

| # | Kontrol | Yöntem | Sonuç | Kanıt |
| --- | --- | --- | --- | --- |
| G1 | Yabancı `Origin` için CORS izni verilmez | istek | geçti | `Access-Control-Allow-Origin` yok |
| G2 | API güvenlik başlıkları | istek | geçti | `nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer` |
| G3 | Hatalı girdi iç ayrıntı sızdırmaz | istek | geçti | `400 VALIDATION_ERROR` |
| G4 | Web arayüzünde script CSP'si | kod | **kaldı** | `script-src` yok |
| G5 | Repoda sır yok | kod | geçti | yalnız `.env.example` dosyaları; anahtar desenine uyanlar test verisi. Git geçmişi taranmadı |
| G6 | Herkese açık yorum ve oy uçlarında hız sınırı | kod | **kaldı** | `modules/feedback/routes.go` içinde sınır yok |
| G7 | Erişilebilir bilinen bağımlılık açığı yok | tarama | **kaldı** | GO-2026-7051 (bulgu 1); sonradan #485 ile `work`'te giderildi |

### 5.6 Kapsam dışı

Gerçek SSO, e-posta ve ödeme sağlayıcıları; müşteri portalı ve widget akışları; mobil ve masaüstü uygulamaları; Traefik ve Next.js arkasından uçtan uca deneme.

## 6. Yapılırken karşılaşılan sorunlar

- Yük testi geliştirici bilgisayarında koşturulamadı (Docker kaynakları yetmedi); GitHub Codespaces kullanıldı.
- Sızma testinde ikinci organizasyon açmak için **yalnız test veritabanında** açık kayıt açıldı.
- İlk turda "kaldı" görünen üç madde (izleyici yazma, `.svg` sunumu, indirme linki imzası) deneme hatasıydı; düzeltilmiş denemelerle geçti.
