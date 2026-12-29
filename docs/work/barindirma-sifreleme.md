# Barındırma ve şifreleme denetimi (TMS-85)

Denetim tarihi: 29.12.2026. Kaynaklar: `compose.prod.yml`, `docs/deploy-dokploy.md`, `docs/DISASTER_RECOVERY.md`, uygulama kodu, canlı adreslerin HTTP yanıtları ve DigitalOcean belgeleri. DigitalOcean panelinde droplet ve yedek alanı ayarlarına bakıldı (yalnız okuma). Dokploy paneline bakılmadı.

Durum: **Var** doğrulandı. **Eksik** yapılmamış. **Doğrulanmadı** panelden veya sağlayıcıdan teyit gerekiyor.

## Barındırma konumu

| Ne | Değer | Kaynak |
| --- | --- | --- |
| Uygulama sunucusu | DigitalOcean droplet, Frankfurt (Almanya) | İki sunucu IP'si için DigitalOcean'ın [coğrafi IP listesi](https://digitalocean.com/geo/google.csv) |
| Veritabanı, dosyalar, kuyruk, arama | Aynı sunucudaki Docker volume'ları | `compose.prod.yml` |
| Yedek hedefi | DigitalOcean Spaces, `clickfix-server-backups` | `docs/deploy-dokploy.md` |
| Yedek bölgesi | Frankfurt (`fra1`), sunucuyla aynı bölge ve aynı hesap | DigitalOcean paneli |

Veriler Türkiye dışında tutuluyor. KVKK yurt dışına aktarım koşullarını hukuk biriminin değerlendirmesi gerekir.

## Disk şifreleme

| Kontrol | Durum | Not |
| --- | --- | --- |
| Sunucu diski (Postgres, SeaweedFS, Redis, Meilisearch) | Eksik | Sunucuya bağlı Volume yok, veriler droplet'in yerel diskinde. DigitalOcean'ın [droplet belgesi](https://docs.digitalocean.com/products/droplets/details/features/) bu diskin şifreli olduğunu söylemiyor. [Volumes](https://docs.digitalocean.com/products/volumes/details/features/) LUKS ile şifreli |
| Uygulama içi sırlar (kanal, entegrasyon bilgileri) | Var | AES-256-GCM, `backend/internal/platform/crypto` |
| Kayıtlı kart bilgisi | Var | AES-GCM, `backend/internal/platform/payments/cardvault.go` |
| Yüklenen dosyalar | Eksik | Uygulama nesne depoya şifrelemeden yazıyor, koruma disk şifrelemesine bağlı |

## Aktarım şifreleme

| Kontrol | Durum | Not |
| --- | --- | --- |
| Dış adreslerde HTTPS | Var | Let's Encrypt, HTTP istekleri 301 ile HTTPS'e gidiyor (`getclickfix.com`, `api.getclickfix.com`) |
| HSTS, web | Var | `getclickfix.com` |
| HSTS, API | Var | API, web ile aynı değeri gönderiyor (CF-278); yerel HTTP geliştirmede gönderilmez |
| Sunucu içi bağlantılar (Postgres, Redis, S3, arama) | Eksik | Şifresiz (`DB_SSLMODE=disable`, `http://` S3). Trafik tek sunucudaki özel Docker ağında kalıyor. Servisler ayrı sunuculara taşınırsa TLS gerekir |
| Giden e-posta | Var | TLS zorunlu (CF-279): sunucu STARTTLS önermezse ileti gönderilmez, hata loglanır. Yerel geliştirme için açık bayrak var, prod'da yok sayılır |
| Görüntülü görüşme | Var | DTLS-SRTP (`compose.prod.yml`) |

## Yedek şifreleme

| Kontrol | Durum | Not |
| --- | --- | --- |
| Günlük veritabanı ve dosya yedeği | Var | Postgres son 14, SeaweedFS son 7 (`docs/deploy-dokploy.md`) |
| Yedek aktarımı | Var | Spaces yalnız HTTPS ile çalışıyor |
| Yedeklerin depoda şifrelenmesi | Doğrulanmadı | DigitalOcean'ın [Spaces belgesi](https://docs.digitalocean.com/products/spaces/details/features/) belirtmiyor, yedek alınırken ayrıca şifreleme tanımlı değil |
| Yedeğin ayrı hesapta ve bölgede tutulması | Eksik | Sunucuyla aynı hesapta ve bölgede. `DISASTER_RECOVERY.md` ayrı hesap veya sunucu istiyor |
| Yedek alanında dosya listeleme | Var | Yalnız erişim anahtarıyla |
| Yedek alanına erişim yetkisi | Eksik | Anahtarlar gereğinden geniş yetkili, `DISASTER_RECOVERY.md` yedek kimliğine yalnız yazma istiyor |
| Sürümleme ve erişim kaydı | Eksik | İkisi de kapalı, silinen yedek geri alınamaz |
| CDN | Eksik | Yedek alanında açık, gerek yok |
| `APP_ENCRYPTION_KEY` ayrı yedeği | Doğrulanmadı | Anahtar kaybolursa şifreli alanlar okunamaz |
| Geri yükleme tatbikatı | Doğrulanmadı | Aylık isteniyor, repoda kayıt yok |
| Belge ile kurulumun uyumu | Eksik | `DISASTER_RECOVERY.md` `scripts/backup-postgres.sh`, 30 gün saklama ve sağlama toplamı anlatıyor. Canlıda Dokploy yedeği ve 14/7 saklama var |

## Açılan issue'lar

- [CF-277: veri diski](https://github.com/ClickSolveMainTR/clickfix-app-go/issues/492)
- [CF-278: API HSTS](https://github.com/ClickSolveMainTR/clickfix-app-go/issues/493)
- [CF-279: e-postada TLS](https://github.com/ClickSolveMainTR/clickfix-app-go/issues/494)
- [CF-280: yedekleme düzeni](https://github.com/ClickSolveMainTR/clickfix-app-go/issues/495)
- [CF-281: geri yükleme tatbikatı](https://github.com/ClickSolveMainTR/clickfix-app-go/issues/496)
- [CF-282: yedek belgesi](https://github.com/ClickSolveMainTR/clickfix-app-go/issues/497)
- [CF-283: erişim yetkileri](https://github.com/ClickSolveMainTR/clickfix-app-go/issues/498)
