# Talepler

Talep, bir projeye bağlanmış **mevcut konuşmadır** (TMS-46). Ayrı bir talep kaydı yoktur: talebin `uuid`'si ve numarası konuşmanınkidir; mesajlar, atama, departman, SLA ve etiketler konuşmada kalır. Bağ `work_requests` tablosundadır (migration 000280). Kod: `usecase/requests.go`, portal: `usecase/portal_requests.go`.

## Kim görür

- Talebi, **hem projeyi hem o konuşmayı gelen kutusunda** gören kişi görür. Bağlamak kimseye yeni erişim vermez; proje listesinde, kişinin gelen kutusunda göremediği talepler yoktur ve toplama katılmaz.
- Projeyi göremeyen kişiye gelen kutusunda projenin adı değil, yalnız "erişiminizin olmadığı bir projeye bağlı" bilgisi (`hidden`) döner.
- Görünmeyen talep veya proje, hiç olmayanla aynı "bulunamadı" cevabını verir.

## Uçlar

Hepsi `tenant.work.access` ve `tenant.conversations.read` ister; değiştirenler ayrıca `tenant.conversations.manage` ve projede `can_edit` ister.

| Uç | Ne yapar |
| --- | --- |
| `GET /v1/work/projects/{uuid}/requests` | Projenin talepleri. `q`, `status`, `category` ile süzülür |
| `POST /v1/work/projects/{uuid}/requests` | Müşteri adına talep açar (telefonla gelen iş gibi). Müşteriye mesaj gitmez |
| `GET /v1/work/requests/{uuid}` | Konuşmanın projesi, statüsü ve kategorisi |
| `PUT /v1/work/requests/{uuid}` | Konuşmayı projeye bağlar veya başka projeye taşır |
| `PATCH /v1/work/requests/{uuid}` | Statü ve kategori |
| `DELETE /v1/work/requests/{uuid}` | Projeden ayırır; konuşma kalır |

- Bir konuşma aynı anda tek projededir. Taşımak için iki projede de `can_edit` gerekir; eski projeyi göremeyen `409 WORK_REQUEST_LINKED` alır.
- Birleştirilmiş konuşma bağlanamaz (`409 WORK_REQUEST_MERGED`). Arşivdeki projeye talep bağlanamaz (`409 PROJECT_ARCHIVED`).
- Bağ, arada başkası tarafından değiştiyse `409 WORK_REQUEST_CHANGED` döner.
- Konuşmalar birleşince bağ, kalan konuşma bir projede değilse ona geçer. Bölünen konuşmanın yeni parçası aynı projeye girer. [Görevlerin](#talepten-görev-tms-51) bağı birleşmede taşınır, bölünmede taşınmaz.

Panelden talep açarken yazılan ilk not, talep açıldıktan sonra konuşmanın kendi mesaj ucuyla **iç not** olarak eklenir. Not kaydedilemezse talep açık kalır ve ekran yalnız notu yeniden dener.

## E-posta kutuları (TMS-48)

Kod: `usecase/mailboxes.go`; ekran: kanal ayarlarında "Gelen e-postalar nereye gitsin?" (`mailbox-target-field.tsx`), projenin Talepler sekmesinde adresler (`project-mailboxes.tsx`). Tablo: `work_mailboxes` (migration 000298).

Bir e-posta kanalı **bir projeye** veya **bir departmana** bağlanabilir. Bağlı değilse e-postalar eskisi gibi yalnız gelen kutusunda açılır. Bir projenin birden çok kutusu olabilir. E-postanın nasıl alındığı fark etmez: IMAP ve Resend Inbound aynı yoldan (`conversations` `Receive`) geçer. POP yoktur; IMAP aynı sunucularda onun yerini tutar.

- Projeye bağlı kutuda, projeye **davetli** ve doğrulanmış bir adresten gelip **konuşma açan** e-posta projenin talebi olur. Bağ, ilk mesajla aynı transaction'da yazılır.
- Öteki e-postalar projenin [bekleme kutusuna](#bekleme-kutusu-tms-50) düşer.
- Departmana bağlı kutuda yeni konuşma o departmanda açılır (`department_source = rule`); AI departman tahmini çalışmaz.
- Yanıtlar var olan konuşmaya düşer ve bağı değiştirmez: projeden ayrılmış konuşma, müşteri yazınca geri bağlanmaz. Kutuyu bağlamak eski konuşmalara dokunmaz.
- Ekibin gelen kutusundan kendisinin başlattığı konuşma kendiliğinden bağlanmaz.
- E-posta hiçbir durumda kaybolmaz: proje arşivdeyse veya modül kapalıysa konuşma yalnız gelen kutusunda açılır.
- Bağlanan talep denetim kaydına sistem aktörüyle `work.requests.received`, yönlendirme değişikliği `work.mailboxes.routed` veya `.cleared` olarak yazılır.

| Uç | Kim |
| --- | --- |
| `GET /v1/work/projects/{uuid}/mailboxes` | Projeyi gören |
| `GET /v1/work/mailboxes/{kanal uuid}` | `tenant.channels.read`; görmediği projenin adı yerine `hidden` döner |
| `PUT /v1/work/mailboxes/{kanal uuid}` | `tenant.channels.manage` ve projede `can_edit_settings`; kutu başka projeden alınıyorsa orada da |

`409` kodları: `WORK_MAILBOX_LINKED` (görmediği projeye bağlı), `WORK_MAILBOX_CHANGED` (başkası daha hızlıydı), `PROJECT_ARCHIVED`.

### Gönderen kontrolü (TMS-49)

Kod: `platform/channels/email/sender.go`. E-postadaki "Kimden" serbest metindir; herkes oraya bir müşterinin adresini yazabilir. Bu yüzden her gelen e-postada gönderen kontrol edilir ve sonuç mesajın `sender_check` alanına yazılır.

Gönderen şu iki yoldan biriyle doğrulanır:

- **DKIM:** imzayı biz doğrularız; imzalayan alan adı "Kimden" ile aynı kuruluşun olmalıdır (`mail.acme.com`, `acme.com` için geçerlidir).
- **SPF:** gönderenin IP'sini görmediğimiz için sonucu e-postayı alan sunucudan okuruz. Yalnız kendi sonucunu her zaman en üste yazan sunuculara güvenilir: Resend (SES) ve Gmail IMAP. Zarf adresi "Kimden" ile birebir aynı olmalıdır; yoksa bize yönlendirme yapan kutu her göndereni doğrulatırdı. Başka IMAP sunucularında yalnız DKIM geçerlidir.

Doğrulanmamış sayılan öteki durumlar: birden çok "Kimden", "Kimden"den farklı bir yanıt adresi (`reply_to`) ve DNS'in cevap vermemesi.

- Doğrulanmamış e-posta **kaybolmaz**: gelen kutusunda uyarıyla görünür, projeye bağlı kutuda talep olmaz, [bekleme kutusunda](#bekleme-kutusu-tms-50) onay bekler.
- Var olan konuşmaya gelen doğrulanmamış yanıt o konuşmaya düşer ve uyarı taşır.
- Departman yönlendirmesi bundan etkilenmez.
- Web sitesi formu müşterinin adresini yanıt adresine yazıyorsa o e-postalar da doğrulanmamış sayılır.

### Bekleme kutusu (TMS-50)

Kod: `usecase/waiting_requests.go`; ekran: projenin Talepler sekmesi ve gelen kutusunda konuşmanın proje bölümü (`waiting-requests.tsx`). Tablo: `work_waiting_requests` (migration 000299). Satır yalnız karar beklenirken vardır.

| Neden | Ne zaman |
| --- | --- |
| `uninvited` | Adres projenin müşterileri arasında yok, ya da portal hesabı kapalı veya kişi engelli |
| `unverified` | Göndereni doğrulanamadı; adres davetli olsa da bekler |

- Projeye eklenmiş adres, daveti henüz kabul etmemiş veya davetin süresi dolmuş olsa da davetlidir. Daveti geri çekmek veya müşteriyi çıkarmak bunu bitirir.
- Bekleyen e-posta gelen kutusunda **normal bir konuşmadır**; yalnız talep değildir, portalda da görünmez.
- **Onaylamak** konuşmayı projeye bağlar (`work.requests.approved`). Göndereni davet etmez: aynı kişinin sonraki **yeni** e-postası yine bekler. Beklememesi için kişi "Müşteriler" sekmesinden davet edilir.
- **Reddetmek** e-postayı yalnız bekleme kutusundan çıkarır (`work.requests.rejected`). Konuşma kapanmaz, çünkü kapanış tanınmayan bir adrese anket gönderebilir. Gönderene haber verilmez, kişi engellenmez. Aynı konuşmaya gelen yanıt onu geri getirmez.
- Konuşma elle herhangi bir projeye bağlanırsa beklemekten çıkar. Birleştirme ve bölme beklemeyi de taşır; talep olan konuşma beklemez.
- Listeyi talepler gibi yalnız hem projeyi hem konuşmayı gören kişi görür. Karar için `tenant.conversations.manage` ve projede `can_edit` gerekir. Arşivdeki projede karar verilemez.

| Uç | Ne yapar |
| --- | --- |
| `GET /v1/work/projects/{uuid}/waiting-requests` | Bekleyenlerin en yenileri ve toplamı |
| `PUT /v1/work/requests/{uuid}` | Onaylar (projeye bağlama ucu) |
| `DELETE /v1/work/requests/{uuid}/waiting` | Reddeder |

### Otomatik yanıt döngüsü ve konu birleştirme (TMS-49)

- Kendini otomatik olarak tanıtan e-postalar (`Auto-Submitted`, `Precedence`, liste postası, boş `Return-Path`) konuşma açmaz.
- AI yanıtları ve otomatik mesajlarımız `Auto-Submitted: auto-replied` taşır; iki ClickFix kutusu birbirini yanıtlamaz.
- Kendini tanıtmayan yanıtlayıcılar için sınır vardır: bir kutudan aynı kişiye saatte en çok 10 otomatik e-posta gider (bütün konuşmaları birlikte sayılır). Fazlası `auto_reply_loop` hatasıyla gelen kutusunda görünür. Ekibin yazdıkları sınıra girmez.
- Yanıt önce konunun kök `Message-ID`'siyle, bulunamazsa yanıtladığı herhangi bir mesajla konuşmasına bağlanır. Ekibin başlattığı konuşmaya gelen yanıt da böyle bulunur. Konu başlığına bakılmaz: aynı başlık başka bir müşterinin olabilir.

### Giden e-postanın adresi (TMS-49)

Yanıtlar işletmenin **kendi** alan adından gider; ClickFix'in işletmelere alt alan adı vermesi yapılmadı. Adres kanal ayarındaki gönderen adresidir (konuşmanın markasında destek adresi varsa o). Resend ile gönderimde alan adı, kanal eklerken veya kanal ayarlarında açılan sihirbazla kaydedilip doğrulanır; doğrulanmamış veya başka organizasyonun alan adıyla kaydedilemez.

- `destek.acme.com` gibi bir alt alan adı önerilir. DMARC kaydının adı (`dmarc_name`) buna göre verilir; şirketin var olan DMARC kuralı alt alan adı için de geçerli sayılır.
- Gönderen adresi boşsa yanıtlar ortak alan adındaki yönlendirme adresinden gider.
- Yanıtlar `Reply-To` ile ClickFix'e döner. Bu adrese yazılan **yeni** e-postaların gelmesi için işletme onları yönlendirme adresine iletmelidir.

## Statü ve kategori

Liste olarak [görev ayarlarındaki](yapilandirma.md) gibi miras alınırlar: `request_status` ve `request_category`.

- Statünün kategorisi `open`, `pending` veya `resolved`'dır ve konuşmanın durumuna bağlıdır (ertelenen konuşma `pending`, spam ve kapalı olanlar `resolved` sayılır).
- Talebin statüsü seçilince konuşmanın durumu da **gelen kutusunun kurallarıyla** değişir. O kurallar izin vermezse `400`, `status_uuid` / `refused` döner.
- Konuşmanın durumu gelen kutusunda değişirse talep, o durumun ilk statüsünü gösterir. Bunu veritabanındaki `work_request_status()` hesaplar; ayrıca kayıt yazılmaz.
- Başka projeye taşınınca statü ve kategori sıfırdan başlar.

## Talepten görev (TMS-51)

Kod: `usecase/request_tasks.go`; ekran: gelen kutusunda konuşmanın proje bölümü (`request-tasks.tsx`), görev sayfasında "Müşteri talepleri" (`task-requests-card.tsx`), projenin "Görev ayarları" sekmesinde eşleme (`request-targets-card.tsx`). Tablolar: `work_request_tasks` ve `work_request_targets` (migration 000301).

- Bir talebin birden çok görevi, bir görevin birden çok talebi olabilir. Görev herhangi bir projede olabilir.
- **Görev bitince talep kendiliğinden çözülmez.** Talep "Görev bitti" gösterir; müşteriye haber verip talebi destek görevlisi kapatır. Gösterge talep listesinde de vardır. Birden çok görev varsa hepsi kapanana kadar `2/3 görev kapandı` yazar; hepsi iptal edildiyse "Görev iptal".
- Göreve konuşmadan hiçbir metin kopyalanmaz; yalnız konu, formda değiştirilebilen başlık olarak önerilir.
- Bağ kimseye yeni erişim vermez. Göremediği görev kişiye adıyla değil, sayıyla gösterilir (`progress` hepsini sayar); görev sayfasında göremediği talepler de öyle (`hidden`). Kişi böylece göremediği bir görevin de bittiğini bilir. Portalda görevler hiç görünmez.
- Görev açmak talebin projesinde ve görevin projesinde `can_edit`, var olan görevi bağlamak talebin projesinde `can_edit` ve görevi görmek ister. İkisi de ayrıca `tenant.conversations.manage` ister. Talebin projesi arşivdeyse bağ değişmez.
- Bağ talebindir: talep başka projeye taşınınca kalır, projeden ayrılınca silinir (görev silinmez). Birleştirme görevleri kalan konuşmaya taşır; bölmede hepsi ilk konuşmada kalır.

**Görev hangi projede açılır?** Projenin ayarında, taleplerinin görevleri için kategori ve departman eşlemeleri vardır. Sıra: talebin kategorisi, konuşmanın departmanı, eşleme yoksa talebin kendi projesi. Bu yalnız öneridir; görevi açan kişi değiştirebilir.

- Eşlemeyi `can_edit_settings` yetkilisi, gördüğü bir projeye yapar. Eşleme erişim vermez: o projede görev açamayan kişiye projenin adı söylenmez, başka proje seçmesi istenir.
- Arşivdeki projeye eşleme geçersiz sayılır, sıradaki kurala bakılır.
- Kategori listesi değişince (projeye özel liste, mirasa dönüş) eşleme aynı adlı kategoriye geçer; yoksa silinir.

| Uç | Ne yapar |
| --- | --- |
| `GET /v1/work/requests/{uuid}/tasks` | Talebin görevleri, sayılar ve önerilen proje |
| `POST /v1/work/requests/{uuid}/tasks` | Görev açar ve bağlar |
| `PUT`, `DELETE /v1/work/requests/{uuid}/tasks/{task_uuid}` | Var olan görevi bağlar, bağı kaldırır |
| `GET /v1/work/tasks/{uuid}/requests` | Görevin talepleri |
| `GET`, `PUT /v1/work/projects/{uuid}/request-targets` | Eşlemeler; `project_uuid` boşsa o eşleme silinir |

## SLA politikası (TMS-52)

Kod: `usecase/project_sla.go` (seçim), `modules/sla/usecase/clocks.go` (süre); ekran: projenin "Görev ayarları" sekmesi (`project-sla-card.tsx`). Sütun: `work_projects.sla_policy_id` (migration 000305).

Süreler, çalışma saatleri ve tatiller SLA modülünde tanımlanır; proje hazır politikalardan birini **seçer**. Talebin politikası şu sırayla bulunur:

1. Projenin politikası.
2. Konuşmanın departmanının politikası. Konuşmanın departmanı yoksa **projenin sahibi olan departman** sayılır; çalışma saatleri için de öyle.
3. Markanın, sonra şirket sözleşmesinin politikası.
4. Koşulu uyan ilk politika.

- Kapalı olan veya talebin önceliği için süresi bulunmayan politika atlanır, sıradakine bakılır.
- Süre çalışma saati dışında, tatilde ve müşteri beklenirken durur. Hiçbir yerde çalışma saati yoksa süre 7/24 işler; ekran bunu söyler.
- Talep projeye bağlanınca, taşınınca veya ayrılınca süreleri yeniden hesaplanır. Projenin politikası veya sahibi, departmanın politikası veya saatleri değişince organizasyonun açık konuşmaları birkaç saniye içinde yeniden hesaplanır.
- Politikayı silmek projedeki seçimi kaldırır.

| Uç | Kim |
| --- | --- |
| `GET /v1/work/projects/{uuid}/sla-policy` | Projeyi gören; seçenekler yalnız seçebilene döner |
| `PUT /v1/work/projects/{uuid}/sla-policy` | Projede `can_edit_settings`; `policy_uuid` boşsa seçim kalkar |

## SLA uyarısının alıcıları (TMS-53)

Kod: `notifications/consumer.go` (`slaRecipients`), sorgu: `ListSLARecipients`. Kural yalnız proje taleplerinde değil, **bütün konuşmalarda** geçerlidir.

| An | Kime |
| --- | --- |
| Uyarı eşiği (politikanın `warning_percent` değeri, varsayılan %80) | Atanan ve ekip lideri. İkisi de yoksa departman yöneticisi |
| Aşım | Atanan, ekip lideri ve departman yöneticisi |

- **Ekip lideri:** konuşmanın ekibinin liderleri. Konuşmanın ekibi yoksa atanan kişinin aynı departmandaki ekiplerinin liderleri.
- **Departman yöneticisi:** İş Yönetimi'nde departmanda `manager` rolü verilmiş kişi ([yetki.md](yetki.md)). Departman ekranındaki lider, ekip lideridir; yönetici sayılmaz. Üstteki organizasyon yöneticisi de sayılmaz.
- **Departman:** konuşmanınki; yoksa projenin sahibi olan, o da yoksa ekibin departmanı.
- Lider ve yönetici ancak konuşmayı gelen kutusunda **görebiliyorsa** haber alır. Bütün konuşmaları görme izni (`tenant.conversations.read_all`) olmayan yönetici, başka ekibe atanmış konuşmanın uyarısını almaz.
- Kişi iki rolde de olsa tek bildirim alır. Kanalları kendi bildirim tercihleri belirler; aşımda uygulama içi bildirim kapatılamaz.

## Kategori ve etiket önerisi (TMS-74)

Kod: `usecase/request_suggestion.go`; ekran: gelen kutusunda konuşmanın proje bölümü (`request-suggestion.tsx`).

- "Kategori ve etiket öner" butonu talebi AI'a okutur; bir kategori ve en çok 3 etiket önerir. Yalnız projede geçerli kategorilerden ve organizasyonda var olan etiketlerden seçer, yeni ad üretmez.
- **Öneri kendiliğinden uygulanmaz ve kaydedilmez.** Kullanıcı her öneriyi ayrı "Uygula" ile onaylar. Uygulamak, elle seçmekle aynı uçlardan geçer; denetim ve olay kaydını onlar yazar.
- AI'a konu ile son 40 mesaj gider. İç notlar ve silinmiş mesajlar gitmez. Sığmazsa en eski mesajlar çıkarılır.
- Konuşmada zaten olan etiket ve şimdiki kategori önerilmez. Metin yoksa `no_text`, uyan bir şey yoksa `no_match` döner.
- Metni müşteri yazdığı için [AI kurallarında](ai.md) `customer_data` açık olmalıdır; kapalıyken buton görünmez.

| Uç | Kim |
| --- | --- |
| `POST /v1/work/requests/{uuid}/label-suggestion` | Talebi değiştirebilen (`PATCH` ile aynı izinler) |

## Özet (TMS-73)

Gelen kutusunda konuşmanın proje bölümündeki "Özetle" butonu müşteriyle yazışmayı AI ile özetler. `customer_data` kapalıyken görünmez. Kurallar ve uç: [ai.md](ai.md#özet-tms-73).

## Müşteri portalı

Adresi `/portal/{organizasyon}`dır (TMS-47). Panelden ayrı bir sitedir: kendi rota grubu (`frontend/src/app/(portal)`), kendi girişi ve kendi oturumu vardır. Ekip adresi projenin "Müşteriler" sekmesinden veya kanal ayarlarından kopyalar.

| Uç (`/v1/work/portal/{organizasyon}/` altında) | Ne yapar |
| --- | --- |
| `GET projects`, `GET projects/{uuid}/request-categories` | Müşterinin projeleri; yeni talepte seçilebilen kategoriler |
| `GET projects/{uuid}/requests`, `GET requests/{uuid}`, `GET requests/{uuid}/messages` | Talepler ve mesajları |
| `POST projects/{uuid}/requests` | Talep açar (konu, kategori, mesaj, dosyalar) |
| `POST requests/{uuid}/messages` | Mesaj yazar veya dosya ekler |
| `POST requests/{uuid}/attachments/{uuid}/signed-url` | Dosya için kısa ömürlü bağlantı |

### Yazma (TMS-47)

Kod: `usecase/portal_messages.go`, konuşma tarafı `conversations/usecase/portal.go`, kanal `platform/channels/portal`.

- Portaldan açılan talep, `portal` türündeki gelen kutusunda **normal bir konuşmadır**. Ekip onu öteki kanallar gibi gelen kutusundan yanıtlar; ayrı bir yanıt ekranı yoktur. Kutu, organizasyonun ilk portal talebinde kendiliğinden açılır, elle bağlanamaz ve silinemez, planın kanal sayısına girmez.
- Kutu duraklatılırsa yeni talep açılamaz (`409 PORTAL_PAUSED`); var olan taleplere yazılabilir. Arşivdeki proje de yalnız yeni talebi kapatır (`409 PROJECT_ARCHIVED`).
- `all` rolündeki müşteri iş arkadaşının talebine de yazabilir. Mesaj kendi adıyla görünür.
- Çözülmüş veya kapatılmış talebe müşteri yazınca talep yeniden açılır.
- Müşterinin portal hesabı kapalıysa ekibin yanıtı `no_recipient` ile başarısız olur; ekip bunu gelen kutusunda görür.
- Bir mesajda en çok 5 dosya olur. Hepsinin toplamı organizasyonun tek dosya sınırını aşamaz ve depolama kotasından düşer. Taramadan geçemeyen tek dosya bile varsa mesaj da kaydedilmez.
- `key` her mesajda yenidir. Yanıtı kaybolan istek aynı `key` ile yinelenirse mesaj ikinci kez kaydedilmez.
- Müşteri başına 15 dakikada en çok 10 talep ve 60 mesaj.
- Talep açmak denetim kaydına müşteri adına yazılır (`work.requests.opened`). Mesajlar ayrıca yazılmaz; kayıt mesajın kendisidir.
- Portal açık talebi 15 saniyede bir yeniler. Müşteriye "yanıt geldi" e-postası gitmez.

### Tarayıcıdaki oturum

Portal jetonu tarayıcıdaki koda verilmez. `frontend/src/app/api/v1/work/portal/[organization]/[...path]/route.ts` girişte jetonu cevaptan çıkarıp `HttpOnly` çereze koyar ve sonraki isteklere kendisi ekler. Çerezin yolu tek organizasyonun portalıdır. Bu rota panel oturumunu hiç okumaz.

### Müşteri ne görür

Talepler **yalnız** `work_portal_visible_requests`, mesajlar yalnız `work_portal_visible_messages` view'undan okunur; yeni bir portal sorgusu da oradan okumalıdır:

- Müşteri projeye kabul edilmiş olmalı; hesabı açık, kişi engelsiz olmalıdır.
- `own` rolü kendi taleplerini görür. `all` rolü, projede veya hesapta verilmiş olsun, **kendi şirketinin** taleplerini görür; başka şirketinkini asla görmez. Şirketi olmayan müşteri yalnız kendi taleplerini görür.
- Cevapta talebin konusu, projenin adı, statü ve kategorinin adı ile müşteriye giden mesajlar bulunur. İç notlar, görevler, ekipten kişilerin adları ve gelen kutusu ayrıntıları hiç yoktur. Bunu `requests_privacy_test.go` ayrıca denetler; portala alan ekleyen değişiklik o testi de günceller.
