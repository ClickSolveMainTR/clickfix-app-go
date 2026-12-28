# Saklama ve periyodik imha (TMS-83)

Süresi dolan İş Yönetimi verisi 6 ayda bir imha edilir ve her imha bir tutanak bırakır. Ekran: `/work/privacy?tab=retention` (`tenant.work.admin`).

**Süreler kapalı gelir.** Organizasyon bir tipe süre girmeden o tipten hiçbir şey silinmez. Ekrandaki öneriler taslaktır; hukuk danışmanı doğrulamalıdır.

## Ne imha edilir

| Süre | Ne olur |
| --- | --- |
| `deleted_task_days` | Silinen görevin yorumları, süre kayıtları, etiketleri ve dosyaları silinir; metni ve kişi bağları temizlenir. Satır `purged_at` ile kalır, çünkü numara `MAX(number) + 1`'dir: satır da silinse görev kodu yeniden verilebilirdi. Tek başına silinen görev dosyaları da temizlenir |
| `time_entry_days` | Biteli bu kadar gün olan süre kayıtları silinir |
| `access_record_days` | Sonuçlanmış erişim talepleri, bitmiş acil durum erişimleri, son tarihi geçmiş yetki gözden geçirmeleri ve sohbet incelemeleri silinir. Açık kalan gözden geçirme ve süresi dolmamış inceleme silinmez; karar verilmemiş inceleme talebi, açıldığı günden itibaren sayılır |
| `channel_message_days` | Yalnız kanal mesajları silinir; birebir ve grup sohbetleri kalır |
| `departed_member_days` | Organizasyondan ayrılan kişi anonimleştirilir |

Arşivlenmiş projeler, silinmemiş görevler ve denetim kaydı hiçbir zaman silinmez.

## Ayrılan kişiler

`organization_members` üzerindeki trigger ayrılma tarihini `work_departures`'a yazar; çıkarma, kendi ayrılma, SCIM ve hesap silme böyle yakalanır. Kişi geri dönerse bekleyen anonimleştirme iptal olur. Bu sürümden önce ayrılanlar, denetim kaydında işlemleri varsa migration anında ayrılmış sayılır.

Süre dolunca kişinin bu organizasyondaki İş Yönetimi kayıtları yeni, adsız ve kapalı bir `users` satırına bağlanır. Eşleşme hiçbir yerde saklanmaz. Hesaba ve diğer organizasyonlara dokunulmaz.

**Denetim kaydı değişmez.** `actor_id` satırda kalır, ad okuma anında gizlenir ([denetim.md](denetim.md)).

**`users`'a bağlı yeni bir `work_` kolonu eklerken** onu `queries/work_retention.sql`'deki `AnonymizeWorkRecords`'a da ekleyin. `TestRetentionAnonymizes` kolonları şemadan okur ve eksik olanı söyler.

## İş

`app:work:retention` her gün 03.00 UTC'de çalışır (`usecase/retention_run.go`), modülü kapatmış organizasyonları da işler.

1. İmhadan 7 gün önce yöneticilere kayıt sayısıyla haber verir. **Bildirim gitmeden ve 7 gün geçmeden imha olmaz.**
2. Günü gelince tutanağı açar ve 200'lük partilerle siler. Her parti, tutanaktaki sayısıyla aynı transaction'dadır; yarıda kalan iş ertesi gün sürer ve sayılar iki kez eklenmez.
3. Tutanağı kapatır, sıradaki imhayı 6 ay sonraya alır. Silinecek veri yoksa da tutanak oluşur.

Bir süre açılır veya kısaltılırsa sıradaki imha en az 7 gün sonraya alınır ve yeniden bildirilir. Yarıda kalan işte süre uzatılırsa uzun olan geçerlidir; kapatılan tip atlanır.

Tutanakta (`work_destruction_reports`) yalnız tarihler, uygulanan süreler ve sayılar vardır. Aynı sayılar denetim kaydına da yazılır (`work.retention.completed`); tutanak sonradan değişirse fark buradan görülür.

## Uçlar

| Uç | Not |
| --- | --- |
| `GET /v1/work/retention` | Süreler, sıradaki imha ve o gün silinecek sayılar |
| `PUT /v1/work/retention` | Step-up ister; `null` veya gönderilmeyen alan süresizdir |
| `GET /v1/work/retention/reports` | Tutanaklar |

## Bilinen sınırlar

- Serbest metinde geçen adlar (görev açıklaması, yorum, süre notu) bulunamaz; anonimleştirmeden sonra da kalır.
- Yalnız İş Yönetimi kapsanır. Destek konuşmaları Ayarlar > Gizlilik'teki sürelere bağlıdır. Oradaki ek dosya süresi görev dosyalarını da siler.
- Wiki sayfaları, eski sürümleri ve çöp kutusundakiler hiçbir süreye bağlı değildir. Kişisel notlar üyelik bitince hemen silinir ([wiki.md](wiki.md)).
- Süre kayıtları silinince eski toplamlar ve tahmin önerisinin (TMS-75) geçmişi azalır.
- Yedeklerdeki veri yedeğin kendi süresi dolunca gider.
