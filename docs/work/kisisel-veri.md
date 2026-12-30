# Kişisel veri, aydınlatma ve başvurular (TMS-82, TMS-84)

İş Yönetimi'nin hangi tabloda hangi kişisel veriyi tuttuğu ve aydınlatma metinlerinin kime gösterilip kimin okuduğu burada anlatılır. Ekran: `/work/privacy` (`tenant.work.admin`).

## Aydınlatma metinleri

- Çalışan (`employee`) ve müşteri (`customer`) için ayrı metin vardır. Hazır metin gelmez; organizasyon kendi metnini yayınlar.
- **Yayınlanan sürüm değişmez.** Düzeltme yeni sürümdür ve herkes yeniden okur.
- **Okumak rıza değildir.** Düğme "Okudum"dur; açık rızalar `contact_consents`'tedir.
- Yalnız ilk okuma kaydedilir (`work_privacy_reads`). Kayıt, üyelik veya portal hesabı bitince de kalır. Kişi silinince (KVKK) kimliği gider, okundu kaydı anonim kişide kalır.
- Çalışan metni, İş Yönetimi kanallarının bir soruşturmada iki yetkilinin kararıyla okunabileceğini (TMS-64, [yetki.md](yetki.md#sohbet-incelemesi)) söylemelidir. İfadeyi organizasyonun hukuk danışmanı onaylar; ClickFix metni kendisi değiştirmez.
- Destek erişimi ve başkası adına açılan oturum okundu yazamaz (`403 PRIVACY_NOTICE_ON_BEHALF`) ve metni okumaya zorlanmaz.
- Kişiler birleşince kayıtlar kalan kişiye geçer; ikisi de okuduysa eski tarih kalır. Müşterinin veri dışa aktarımında `privacy_reads.json` olur.

Çalışan, okuyana kadar `/work` sayfalarında kapatılamayan pencere görür. Bu yalnız web arayüzünün kuralıdır: API okumayanı engellemez, mobilde pencere yoktur. Metin yüklenemezse sayfa açık kalır.

## Uçlar

| Uç | Kim |
| --- | --- |
| `GET /v1/work/privacy/inventory` | `tenant.work.admin` |
| `GET`, `POST /v1/work/privacy/notices` | `tenant.work.admin` |
| `GET /v1/work/privacy/notices/{uuid}/reads` | `tenant.work.admin`; müşteri metninde ayrıca `tenant.contacts.read` |
| `GET /v1/work/privacy/notice`, `POST /v1/work/privacy/notices/{uuid}/read` | İş Yönetimi kullanıcısı |
| `GET /v1/work/portal/{organization}/privacy-notice`, `POST .../privacy-notices/{uuid}/read` | Portal oturumu |

Portal ekranı (TMS-47) girişten sonra `must_read` doğruysa metni gösterir; müşteri "Okudum" demeden portalı kullanamaz, yalnız çıkabilir. `409 PRIVACY_NOTICE_SUPERSEDED` gelirse yeni sürümü gösterir. Metin sonradan sayfanın altından açılır.

Verinin ne kadar saklandığı ve ayrılan kişilerin anonimleştirilmesi: [saklama-imha.md](saklama-imha.md).

## Envanter

Liste `usecase/privacy_inventory.go`'dadır ve her organizasyon için aynıdır. Amaçlar ve hukuki sebepler taslaktır; hukuk danışmanı doğrulamalıdır.

**Yeni bir `work_` tablosu eklerken** onu bu dosyaya yazın: kişisel veri varsa `privacyInventory`'ye, yoksa `withoutPersonalData`'ya. `TestPrivacyInventoryIsComplete` yazılmamış tabloyu ve kişiye bağlı olup listelenmemiş kolonu yakalar. Serbest metin kolonlarını test göremez; onları siz ekleyin. Örnek: `work_mcp_approvals.arguments` (MCP aracının maskelenmiş argümanları, [mcp.md](mcp.md)) ve `decision_reason`; satırlar kişinin üyeliğiyle silinir.

Görev, proje, wiki sayfası, **kişisel not** ve iş kanalı mesajı metinlerinin (ilk 4000 karakter) ve taleplerin konu ile müşteri adının bir kopyası arama indeksindedir ([yetki.md](yetki.md#arama)). Silinen veya imha edilen kaydın belgesi olayla birlikte, olay yazmayan silmelerde her gece çalışan temizlikle indeksten kalkar.

Pano (TMS-79) görevlerden kişi başına iş yükünü hesaplayıp gösterir (yeni tablo ya da kayıt yoktur). Projeyi ya da departmanı yönetmeyen yalnız kendi satırını görür ([raporlar.md](raporlar.md#panolar-tms-79)).

## Çalışan başvuruları (TMS-84)

Çalışanın KVKK başvurusunu yönetici kaydeder (`/work/privacy?tab=requests`). `tenant.work.admin` ve `tenant.settings.write` birlikte gerekir. Müşteri başvuruları Ayarlar > Gizlilik'te kalır; iki liste birbirini göstermez. Kayıtlar aynı tablodadır (`data_subject_requests`), işi aynı kuyruk ve günlük süpürme yapar.

| Uç | Ne yapar |
| --- | --- |
| `GET /v1/work/privacy/subjects?q=` | Üyeleri ve organizasyonda izi kalan eski çalışanları bulur |
| `GET`, `POST /v1/work/privacy/requests` | Başvuru kaydı; son tarih başvurudan 30 gün sonradır |
| `GET /v1/work/privacy/requests/{uuid}/download` | ZIP dosyası; 7 gün açıktır, her indirme denetlenir |

**Dışa aktarma** hesap, üyelik, ekip ve rolleri; görev, sprint, milestone, otomasyon kuralı, yorum, bahsetme, zaman kaydı ve görünümleri; notları ve kaydettiği wiki sürümlerini; kişinin yazdığı sohbet ve müşteri mesajlarını; erişim taleplerini, yetki gözden geçirmelerini, istediği veya karar verdiği sohbet incelemelerini (hangi kanal olduğu ve karşı tarafın gerekçesi yazılmaz), acil durum gerekçelerini, okuduğu aydınlatma metinlerini, işlem kayıtlarını ve yüklediği temiz dosyaları içerir. Müşterinin adı ve adresi eklenmez, ama kişinin yazdığı metnin içinde geçebilir. Teslimden önce dosyayı gözden geçirin.

**Silme** yalnız organizasyondan ayrılmış kişiye yapılır (`409 SUBJECT_IS_MEMBER`). Başvurudan sonra yeniden üye olan kişinin başvurusu `cancelled` olur.

| Silinir | Kalır |
| --- | --- |
| Zaman kaydı notu, kişisel görünüm, kişisel not, bahsetme, okundu bilgisi, erişim talebi, bildirim | Çalışılan süreler, görevler, yorumlar, wiki sayfaları, mesajlar, dosyalar |
| Acil durum gerekçesi, `activity_events` içindeki payload, IP ve tarayıcı bilgisi | `work_audit_events` (değiştirilemez) ve `work_privacy_reads` |
| SSO kimliği, API anahtarı, eski dışa aktarma dosyaları | Hesap, başka organizasyon veya platform yetkisi kullanıyorsa |

Hesabı başka bir yer kullanmıyorsa kapatılır ve `AUTH_ACCOUNT_DELETION_GRACE` sonunda anonimleşir; bu sürede platform yöneticisi geri açabilir. Ad, eski kayıtlardan ancak o zaman kalkar. Başkalarının yazdığı metinlerde geçen ad bulunamaz; elle aranmalıdır. Destek tarafındaki kişisel hazır yanıtlar, konuşma görünümleri ve hatırlatıcılar silinmez.

`Service.EraseEmployee` çağıranın transaction'ında çalışır; başka işler de onu çağırabilir. Organizasyon satırını kilitler: transaction bitmeden `activity.Record` çağırmayın, kendi kilidini bekler.

Süreli imha (TMS-83) bu fonksiyonu çağırmaz ve daha dar çalışır: ayrılan kişinin İş Yönetimi kayıtlarını adsız bir hesaba bağlar, asıl hesaba dokunmaz ([saklama-imha.md](saklama-imha.md)). İkisi aynı kişiye hangi sırayla uygulanırsa uygulansın zararsızdır.

30 günlük süre ve silinenlerin kapsamı hukuk danışmanınca doğrulanmalıdır.
