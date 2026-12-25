# Denetim kaydı (TMS-11)

`/v1/work` uçlarında veri değiştiren her işlem ve süresi dolan yetkiler `work_audit_events` tablosuna yazılır. Tabloya yalnız satır eklenir; `UPDATE`, `DELETE` ve `TRUNCATE` veritabanında `WORK_AUDIT_APPEND_ONLY` hatasıyla reddedilir. Her organizasyonun kayıtları kendi hash zincirini oluşturur.

`activity_events` ayrıca yazılmaya devam eder; Ayarlar > Denetim ekranı onu okur. Yeni deponun ekranı TMS-81'dedir.

## Henüz yazılmayanlar

Modül dışındaki bir işlemin İş Yönetimi verisine yan etkisi bu deftere düşmez:

- Organizasyondan çıkarılan üyenin, silinen ekip veya departmanın yetkileri trigger ile silinir.
- Kişi verisi silinince (KVKK) açık portal davetleri de silinir.
- Hesap kapanınca biten süreli yetkiler (TMS-5) `work.roles.expired` ve `work.projects.member_expired` olarak, sistem aktörüyle görünür; hesabı kimin kapattığı görünmez.

Görev kapanınca veya silinince biten sevk (TMS-61) ayrı kayıt yazmaz; görevin kendi kaydı ve `work_task_dispatches` satırındaki `ended_at` ile `end_reason` gösterir.

## Acil durum erişimi

Kişinin acil durum erişimi (TMS-13) açıkken yaptığı her değişikliğin payload'ında `break_glass_uuid` bulunur. Bunu `audit.Append` ekler; yeni işlemlerin ayrıca bir şey yapması gerekmez. Yalnız bu defterde vardır, `activity_events`'te yoktur. Erişimin gerekçesi deftere yazılmaz, çünkü serbest metindir.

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
- İstek id'si, istemci (`web`, `mobile`, `worker`), destek erişimi ve başkası adına oturum context'ten gelir. İstemci bilgisi isteğin kendi beyanıdır.

## Kişisel veri (KVKK)

Satırlar sonradan temizlenemez. Bu yüzden payload'a yalnız uuid, rol, alan adı gibi değerler yazın; ad, e-posta, telefon ve serbest metin yazmayın. `Append` bilinen kişisel alanları anahtar adından tanıyıp atar, ama değerin içine bakmaz. IP adresi ve user agent tutulmaz. Kişinin adı okuma anında hesaptan gelir; silinen hesap "Silinmiş kullanıcı" görünür.

## Okuma

`tenant.work.admin` ve `tenant.audit.read` birlikte gerekir.

| Uç | Ne yapar |
| --- | --- |
| `GET /v1/work/audit` | Kayıtları yeniden eskiye listeler |
| `GET /v1/work/audit/verify` | Zinciri baştan hesaplar; bozuksa ilk bozuk sıra `broken_seq`'tir. Bozuk sonuç, kendi kaydı yazılamasa da döner |

Okumak ve doğrulamak da kaydedilir (`work.audit.read`, `work.audit.verified`). Sayfalar kaymasın diye ilk sayfadaki en büyük `seq`, sonraki sayfalarda `max_seq` olarak gönderilir.

## Korumanın sınırı

Uygulama veritabanına tabloların sahibi olarak bağlanır; bu rol trigger'ı bilerek kapatabilir. Kapatıp satır değiştirir veya silerse doğrulama bunu gösterir. Zincirin tamamını ve `work_audit_heads` satırını yeniden hesaplarsa veya ikisini de tümüyle silerse göstermez. Bunu yakalamak için zincirin son hash'ini veritabanı dışında saklamak gerekir; henüz yapılmıyor.
