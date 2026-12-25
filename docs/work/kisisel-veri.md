# Kişisel veri ve aydınlatma (TMS-82)

İş Yönetimi'nin hangi tabloda hangi kişisel veriyi tuttuğu ve aydınlatma metinlerinin kime gösterilip kimin okuduğu burada anlatılır. Ekran: `/work/privacy` (`tenant.work.admin`).

## Aydınlatma metinleri

- Çalışan (`employee`) ve müşteri (`customer`) için ayrı metin vardır. Hazır metin gelmez; organizasyon kendi metnini yayınlar.
- **Yayınlanan sürüm değişmez.** Düzeltme yeni sürümdür ve herkes yeniden okur.
- **Okumak rıza değildir.** Düğme "Okudum"dur; açık rızalar `contact_consents`'tedir.
- Yalnız ilk okuma kaydedilir (`work_privacy_reads`). Kayıt, üyelik veya portal hesabı bitince de kalır. Kişi silinince (KVKK) kimliği gider, okundu kaydı anonim kişide kalır.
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

**Portal ekranı (TMS-47) son satırdaki uçları bağlamalıdır:** girişten sonra `must_read` doğruysa metni gösterir ve okumayı kaydeder. `409 PRIVACY_NOTICE_SUPERSEDED` gelirse metni yeniden ister. O ekran gelene kadar müşteri metni göremez.

Verinin ne kadar saklandığı ve ayrılan kişilerin anonimleştirilmesi: [saklama-imha.md](saklama-imha.md).

## Envanter

Liste `usecase/privacy_inventory.go`'dadır ve her organizasyon için aynıdır. Amaçlar ve hukuki sebepler taslaktır; hukuk danışmanı doğrulamalıdır.

**Yeni bir `work_` tablosu eklerken** onu bu dosyaya yazın: kişisel veri varsa `privacyInventory`'ye, yoksa `withoutPersonalData`'ya. `TestPrivacyInventoryIsComplete` yazılmamış tabloyu ve kişiye bağlı olup listelenmemiş kolonu yakalar. Serbest metin kolonlarını test göremez; onları siz ekleyin.
