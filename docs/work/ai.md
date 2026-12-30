# AI yönetişimi (TMS-72)

İş Yönetimi verisinin hangi koşulda bir AI sağlayıcısına gidebileceği burada belirlenir. Kod: `usecase/ai.go`; tablo: `work_ai_settings`, proje kolonu: `work_projects.ai_enabled` (migration 000275).

**İş Yönetimi verisi bir modele yalnız `usecase.AI.Run` ile, projesi olmayan metin (departman ve ekip kanalı) `RunInOrganization` ile gider.** Asistana veya otomasyona eklenecek araçlar da buna uyar; `aicore` doğrudan çağrılmaz. MCP araçları modeli ClickFix çağırmadığı, veri kullanıcının kendi bağladığı istemciye gittiği için bu kurala değil, kapsam, proje yetkisi ve panel onayı kurallarına bağlıdır ([mcp.md](mcp.md)).

## Kurallar

Hepsi sağlanmalıdır:

| Kural | Varsayılan | Kod |
| --- | --- | --- |
| Şirketin AI politikası, planı ve platform yapılandırması uygun | AI kapalı | `AI_*` |
| İş Yönetimi'nde AI açık (`enabled`) | açık | `WORK_AI_DISABLED` |
| Projede AI açık (`ai_enabled`) | gizli projede kapalı, diğerlerinde açık | `WORK_AI_PROJECT_DISABLED` |
| Müşteri metni gönderilebilir (`customer_data`), yalnız böyle bir metin varsa | kapalı | `WORK_AI_CUSTOMER_DATA_DISABLED` |
| Sağlayıcı onaylı (`providers`) | liste boş, hiçbiri onaylı değil | `WORK_AI_PROVIDER_NOT_APPROVED` |

- `ai_enabled` `null` ise gizlilik belirler. Proje gizli yapılınca `true` değeri `null`'a döner, `false` kalır; aynı istekte `ai_enabled` gönderilirse o geçerlidir.
- **Gizli projede AI'ı açmak, projenin verisini dış sağlayıcıya göndermek demektir.** Yalnız `can_manage` sahibi açar; projenin açılışı ve her güncellemesi geçerli AI durumunu denetim kaydına yazar.
- Onaylı olmayan yedek sağlayıcıya geçilmez. Yalnız yedek onaylıysa AI kapalıdır.
- Bilinen kişisel veriler (e-posta, telefon, TCKN, TR IBAN, kart) şirketin `mask_pii` ayarından bağımsız olarak hep maskelenir. Ad ve adres güvenilir biçimde maskelenmez.
- Girdi ve cevap `ai_runs`'a yazılmaz, çünkü AI kayıtlarını projeyi göremeyenler de okur. Token, maliyet ve durum yazılır.

## Uçlar

| Uç | Kim |
| --- | --- |
| `GET /v1/work/ai/settings` | İş Yönetimi kullanıcısı |
| `PUT /v1/work/ai/settings` | `tenant.work.admin` |
| `GET /v1/work/projects/{uuid}/ai` | Projeyi görebilen |
| `PATCH /v1/work/projects/{uuid}` (`ai_enabled`) | Projede `can_manage` |

`PUT` ayarların tamamını alır. Değişiklik `work.config.updated` olayını `changed_fields: ["ai"]` ile yazar. Ekranı henüz yoktur.

Proje ucu `reply` görevinin sağlayıcısına bakar. `triage` ve `complex` için başka sağlayıcı ayarlanmışsa kesin cevabı çağrının kendisi verir.

## Kullanan özellikler

- Tahmin önerisi (TMS-75, [gorevler.md](gorevler.md#tahmin-önerisi-tms-75)): yeni görevin ve bitmiş görevlerin başlığını ve açıklamasını gönderir. Görevleri yalnız üyeler yazdığı için `AIContentInternal` kullanır. Müşterinin yazdığı metinden görev açılmaya başlarsa o görevler geçmişten çıkarılmalı veya çağrı `AIContentCustomer` olmalıdır.
- Kategori ve etiket önerisi (TMS-74, [talepler.md](talepler.md#kategori-ve-etiket-önerisi-tms-74)): talebin konusunu ve mesajlarını `AIContentCustomer` ile gönderir.
- Özet (TMS-73, [aşağıda](#özet-tms-73)): görev ve kanal zinciri `AIContentInternal`, talep `AIContentCustomer` ile gider.
- Talep ön analizi (CF-293, [on-analiz.md](on-analiz.md)): talebin konusunu ve mesajlarını, ardından tahmin için konuyu ve önerilen tarifi `AIContentCustomer` ile gönderir; tahmin çağrısı bu yüzden müşteri verisi iznine bağlıdır.

## Özet (TMS-73)

Kod: `usecase/summary.go`; ekran: `ai-summary.tsx` (görev detayı, gelen kutusunda konuşmanın proje bölümü, kanalda açık yanıt zinciri).

| Uç | Kim | AI'a giden |
| --- | --- | --- |
| `POST /v1/work/tasks/{uuid}/summary` | Görevi görebilen | Başlık, açıklama, son 100 yorum |
| `POST /v1/work/requests/{uuid}/summary` | Projeyi ve konuşmayı görebilen (`tenant.conversations.read`) | Konu, son 40 mesaj; iç not gitmez |
| `POST /v1/tenant/work/channels/{uuid}/messages/{messageUuid}/summary` | Kanalı okuyabilen | Mesaj ve son 100 yanıtı |

- **Özet kaydedilmez**, denetim ve olay kaydı yoktur. Dili istekteki `locale` belirler.
- Yazarların adı gönderilmez. Metnin içinde geçen adlar (mention gibi) gider.
- Silinmiş metinler gitmez. Uzun metin kısaltılır, sığmazsa en eskiler çıkar; bir şey dışarıda kaldıysa `partial` döner.
- Metin yoksa AI çağrılmaz, `no_text` döner. Arşivli projede de çalışır.
- Proje kanalında projenin, departman ve ekip kanalında yalnız şirketin AI ayarı geçerlidir.
- Ekip Sohbeti'ndeki birebir ve grup mesajları özetlenmez.

Bilinen sınırlar: gizli bir proje departman veya ekip kanalında konuşulmuşsa projenin AI ayarı bunu durdurmaz. Gelen kutusundaki copilot'un özeti bu kurallara bakmaz; o, konuşmaların genel AI ayarına uyar.

## Yeni bir AI özelliği eklerken

- Kişinin görevi veya projeyi görebildiğini siz kontrol edin; `Run` yalnız verinin çıkıp çıkamayacağına bakar.
- `Content` zorunludur. Girdide müşterinin yazdığı tek bir satır bile varsa `AIContentCustomer` verin; emin değilseniz de öyle.
- Görev veya müşteri metnini `Instructions`'a koymayın; orası maskelenmez.
- Bilgi bankası araması (`Retrieve`) yoktur, çünkü metni ayrıca embedding sağlayıcısına gönderir.
- `triage` ve `complex` görevleri şirketin iç bağlam metinlerini de çağrıya ekler; `reply` eklemez.
- Hataları `handler.writeAIError` ile cevaplayın.
- Ayar kapatılınca başlamış çağrı durmaz, sonraki reddedilir.
