# Messora ile ortak ikon seti (MCF-5)

ClickFix ile Messora birbirinin eklenti, bağlantı ve entegrasyon ekranlarında aynı ikonları kullanır. Bu belge iki yönü de anlatır: ClickFix'in Messora'ya verdiği dosyalar ve Messora'nın ClickFix'e verdiği dosyalar.

## ClickFix'in Messora'ya verdikleri

Dosyalar `frontend/src/assets/brand/` altındadır. Hepsi SVG'dir; harici font ya da görsel kullanmaz.

| Dosya                     | Ne                                                                 | Zemin        | Messora'da nerede                                |
| ------------------------- | ------------------------------------------------------------------ | ------------ | ------------------------------------------------ |
| `clickfix-logo-light.svg` | Yatay logo: siyah disk, yeşil imleç, siyah `clickfix` yazısı       | Açık         | Eklenti listesi, bağlantı ekranı başlığı         |
| `clickfix-logo-dark.svg`  | Yatay logo: siyah disk (beyaz %20 kontur), yeşil imleç, beyaz yazı | Koyu         | Aynı yerler, koyu tema                           |
| `clickfix-circle-ink.svg` | Kare ikon: siyah disk, yeşil imleç                                 | Açık ve koyu | Mesaj yazar rozeti, küçük liste ikonu            |
| `clickfix-tile-green.svg` | Uygulama ikonu: yeşil kare, siyah imleç                            | Açık ve koyu | Kare karo gereken yerler (ör. mağaza tarzı kart) |

Ölçüler ve kurallar:

- Yatay logonun `viewBox` değeri `0 0 480.8 120` (en/boy ≈ 4:1). Yüksekliğiyle boyutlandırın: liste satırında 20–24 px, başlıkta 32 px. Kare ikonlar 16 px ve üstünde okunur.
- Yazı Space Grotesk 600, -0.04em harf aralığıdır ve yola (path) dönüştürülmüştür. Yeniden yazmayın, başka bir fontla dizmeyin.
- Renkler yalnızca kitin üç rengidir: sinyal yeşili `#03FF13`, siyah `#000000`, beyaz `#FFFFFF` (bkz. [brand.md](./brand.md)). İkonu yeniden renklendirmeyin, döndürmeyin, gölge eklemeyin.
- Ad küçük harfle `clickfix` yazılır. İkon tek başınaysa erişilebilir adı "ClickFix" olur.
- Mesaj yazar rozeti: ClickFix'ten gelen mesajlar Messora'da `author.system = "clickfix"` taşır; rozet olarak `clickfix-circle-ink.svg` kullanılır.

## Messora'nın ClickFix'e verdikleri

Kaynak: messora-app-go issue 263 (Messora ekibi, 30 Aralık 2026). Dosyalar `frontend/src/assets/integrations/messora/` altındadır.

| Dosya                    | Balon rengi | Zemin |
| ------------------------ | ----------- | ----- |
| `messora-icon-light.svg` | `#3B4CCA`   | Açık  |
| `messora-icon-dark.svg`  | `#5B6BF0`   | Koyu  |

`viewBox` 0 0 64 64. Beyaz "m" ve yeşil `#2DD4A7` nokta iki varyantta da aynıdır. Messora'nın kuralları:

- Geometri değiştirilmez, işaret döndürülmez, gölge eklenmez.
- İkonun yanındaki ad küçük harfle ve kalın yazılır: `messora`. İkon tek başınaysa erişilebilir adı "Messora" olur.

ClickFix'te ikon satır içi bir bileşendir: `BrandLogo slug="messora"` (`frontend/src/components/brand-logos/messora.tsx`). Temaya göre balon rengini kendisi seçer. SVG dosyaları kaynak olarak tutulur; arayüz onlara istek atmaz. Kullanıldığı yerler:

- **Kanallar > WhatsApp (Messora kartı):** Kart başlığında WhatsApp ikonunun yanında durur.
- **Gelen kutusu, mesaj yazar rozeti:** Messora panelinden yazılan mesajların ve Messora kampanya mesajlarının avatarı Messora ikonudur. Bu mesajların gönderen adı "Messora · Ayşe" ya da "Messora · Kampanya: <ad>" olur. Koşul, mesajda `attributes.external_author` ve `attributes.messora` alanlarının bulunmasıdır.

Messora yeni bir ikon verirse iki SVG dosyası ile `messora.tsx` içindeki yollar birlikte güncellenir.
