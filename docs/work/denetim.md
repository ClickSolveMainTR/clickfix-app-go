# Denetim kaydı (TMS-11, TMS-81, TMS-86)

`/v1/work` uçlarında veri değiştiren her işlem ve süresi dolan yetkiler `work_audit_events` tablosuna yazılır. Tabloya yalnız satır eklenir; `UPDATE`, `DELETE` ve `TRUNCATE` veritabanında `WORK_AUDIT_APPEND_ONLY` hatasıyla reddedilir. Her organizasyonun kayıtları kendi hash zincirini oluşturur.

`activity_events` ayrıca yazılmaya devam eder; Ayarlar > Denetim ekranı onu okur. Bu defterin ekranı `/work/audit`'tir. Defterden üretilen alarmlar ve ihlal çalışma kitabı: [veri-ihlali.md](veri-ihlali.md).

## Henüz yazılmayanlar

Modül dışındaki bir işlemin İş Yönetimi verisine yan etkisi bu deftere düşmez:

- Organizasyondan çıkarılan üyenin, silinen ekip veya departmanın yetkileri trigger ile silinir.
- Kişi verisi silinince (KVKK) açık portal davetleri de silinir.
- Hesap kapanınca biten süreli yetkiler (TMS-5) `work.roles.expired` ve `work.projects.member_expired` olarak, sistem aktörüyle görünür; hesabı kimin kapattığı görünmez.
- Gelen kutusunda birleştirilen veya bölünen konuşmanın proje bağı (TMS-46) kendi kaydını yazmaz; gelen kutusunun birleştirme ve bölme olayları gösterir.

Görev kapanınca veya silinince biten sevk (TMS-61) ayrı kayıt yazmaz; görevin kendi kaydı ve `work_task_dispatches` satırındaki `ended_at` ile `end_reason` gösterir.

## Acil durum erişimi

Kişinin acil durum erişimi (TMS-13) açıkken yaptığı her değişikliğin payload'ında `break_glass_uuid` bulunur. Bunu `audit.Append` ekler; yeni işlemlerin ayrıca bir şey yapması gerekmez. Yalnız bu defterde vardır, `activity_events`'te yoktur. Erişimin gerekçesi deftere yazılmaz, çünkü serbest metindir.

## Sohbet incelemesi

Kanal incelemesinde (TMS-64) okumak da kaydedilir. `work.chat_reviews.read` her sayfa için kanalı, `limit`, `offset`, mesaj sayısı ile ilk ve son mesajın uuid'sini; `work.chat_reviews.file_opened` açılan dosyayı yazar. Mesaj metni ve gerekçe yazılmaz. Kayıt okumayla aynı transaction'dadır: yazılamazsa mesaj dönmez. İzin veya süre nedeniyle reddedilen istek kaydedilmez, çünkü bir şey okunmamıştır.

## Otomasyon

Otomasyon kuralının (TMS-28) yaptığı değişiklikte aktör kuralın sahibidir; payload'daki `automation_uuid` hangi kuralın yaptığını gösterir. Bunu da `audit.Append` ekler.

## Yeni bir işlem eklerken

Kaydı değişikliğin transaction'ında, outbox olayından sonra ve **en son** yazın:

```go
return audit.Append(ctx, q, org, audit.Entry{
	Actor: audit.User(user), Action: "work.tasks.created", Resource: "work.tasks", ResourceUUID: task.Uuid,
	Payload: map[string]any{"key": task.Key},
})
```

- Kayıt yazılamazsa işlem de geri alınır.
- En son yazılır, çünkü commit'e kadar organizasyonun zincirini kilitler ve diğer yazanlar bekler.
- Birden çok organizasyona yazan bir iş, organizasyonları artan sırada yazar.
- Aktörler: `audit.User`, `audit.Agent`, `audit.Customer` (portal hesabı), `audit.System`.
- İstek id'si, istemci (`web`, `mobile`, `worker`, `mcp`), destek erişimi ve başkası adına oturum context'ten gelir. `web` ve `mobile` isteğin kendi beyanıdır; `mcp`, MCP sunucusunun API köprüsüne koyduğu bağlam işaretinden gelir ve istemci taklit edemez ([mcp.md](mcp.md)).

## Kişisel veri (KVKK)

Satırlar sonradan temizlenemez. Bu yüzden payload'a yalnız uuid, rol, alan adı gibi değerler yazın; ad, e-posta, telefon ve serbest metin yazmayın. `Append` bilinen kişisel alanları anahtar adından tanıyıp atar, ama değerin içine bakmaz. IP adresi ve user agent tutulmaz. Kişinin adı okuma anında hesaptan gelir; silinen hesap "Silinmiş kullanıcı" görünür. Organizasyondan ayrılıp anonimleştirilen kişinin ([saklama-imha.md](saklama-imha.md)) o ana kadarki kayıtlarında da ad ve e-posta gizlenir; `actor_id` satırda kalır, zincir değişmez.

Çalışanın silme başvurusu (TMS-84) bu deftere dokunmaz, zincir geçerli kalır. Başvurular `work.subject_requests.created`, `.completed`, `.cancelled` ve `.downloaded` olarak yazılır; payload'da yalnız tür bulunur, kişi yazılmaz. `completed` ve `cancelled` kayıtlarının aktörü sistemdir.

## Okuma

`tenant.work.admin` ve `tenant.audit.read` birlikte gerekir. Dışa aktarmak için ayrıca `tenant.audit.export` gerekir.

| Uç | Ne yapar |
| --- | --- |
| `GET /v1/work/audit` | Kayıtları yeniden eskiye listeler |
| `GET /v1/work/audit/facets` | Defterdeki kaynakları ve işlemleri verir (filtre seçenekleri) |
| `GET /v1/work/audit/export` | Aynı filtrelerle CSV indirir; en yeni 10.000 kayıt |
| `GET /v1/work/audit/verify` | Zinciri baştan hesaplar; bozuksa ilk bozuk sıra `broken_seq`'tir. Bozuk sonuç, kendi kaydı yazılamasa da döner |

Okumak, doğrulamak ve dışa aktarmak da kaydedilir (`work.audit.read`, `work.audit.verified`, `work.audit.exported`); uygulanan filtreler payload'dadır. `facets` kaydedilmez, çünkü hiçbir kaydı göstermez. Sayfalar kaymasın diye ilk sayfadaki en büyük `seq`, sonraki sayfalarda `max_seq` olarak gönderilir.

Liste ve rapor aktarmaları da kaydedilir (TMS-80): `work.projects.exported`, `work.tasks.exported`, `work.requests.exported`, `work.reports.exported`. Payload'da biçim, filtreler, satır ve toplam sayısı vardır. Arama metni yazılmaz, yalnız arama yapıldığı (`searched`) yazılır.

Filtreler: `actor`, `resource`, `action` (virgülle birden çok), `from`, `to`, `hide_reads` ve `max_seq`. Metin araması bilerek yoktur: aranan metin silinemeyen deftere yazılırdı. Aynı nedenle `resource` ve `action` yalnız `work.` ile başlayan slug kabul eder.

## Ekran

`/work/audit` (`features/work/components/work-audit-page.tsx`), `/work` sayfasındaki "Denetim kaydı" butonuyla açılır. Sekmeleri (`?tab=`) Kayıtlar, Alarmlar ve Kurallar'dır.

- Doğrulama sayfa her açıldığında bir kez, sonra yalnız "Yeniden doğrula" ile çalışır. Defterin tamamını okur; defter çok büyürse açılış yavaşlar.
- Okuma, doğrulama ve dışa aktarma kayıtları gizli başlar (`hide_reads`); "Okuma kayıtlarını göster" ile açılır.
- Seçilen günler kullanıcının saat dilimindedir; ekran onları an olarak gönderir. Uç, düz tarihi UTC günü sayar.
- Yeni bir işlem eklerken `activity.json`'a (TR ve EN) `actions.<işlem>` ve yeni kaynaksa `resources.<kaynak>` etiketini de ekleyin; yoksa ekranda ham kod görünür.

## Korumanın sınırı

Uygulama veritabanına tabloların sahibi olarak bağlanır; bu rol trigger'ı bilerek kapatabilir. Kapatıp satır değiştirir veya silerse doğrulama bunu gösterir. Zincirin tamamını ve `work_audit_heads` satırını yeniden hesaplarsa göstermez. Bunu yakalamak için zincirin son hash'ini veritabanı dışında saklamak gerekir; henüz yapılmıyor. Defterin sonundan veya tümünden kayıt silinirse, alarm işi (TMS-86) okuduğu son sırayı bildiği için gece doğrulaması yine de alarm verir.
