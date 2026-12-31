# Geciken görev bildirimi (CF-297)

Bir görevin teslim tarihi geçtiğinde projenin yöneticileri bunu beklemeden öğrenir.

## Açma

- Varsayılan olarak **kapalıdır**. Kapalıyken hiçbir şey gönderilmez ve hiçbir kayıt tutulmaz.
- İş yönetimi ayarlarında, "Şirket" kapsamındaki **Geciken görev bildirimi** kartından açılır.
- Açıp kapatmak `tenant.work.admin` ister. Değişiklik `work.config.updated` olarak denetim kaydına yazılır (`kind: overdue_notices`).
- API: `GET/PUT /v1/work/overdue-notices/settings`.

## Ne zaman gecikmiş sayılır

- Teslim tarihi, organizasyonun saat diliminde bugünden önceyse.
- Görev silinmemişse, durumu "bitti" veya "iptal" kategorisinde değilse ve projesi arşivlenmemişse.

İş her 15 dakikada bir bakar (`app:work:overdue-notices`). Gün, organizasyonun saat diliminde gece yarısı biter; bildirim ondan kısa süre sonra gider. Bir çalışmada organizasyon başına en çok 200 görev ele alınır, kalanlar sonraki çalışmalarda gelir.

## Kime gider

- Projenin yöneticileri ve projenin sahibi departmanın yöneticileri. Yönetici rolü bir kişiye, bir ekibe veya bir departmana verilmiş olabilir; süresi dolmuş geçici roller sayılmaz.
- Bunlardan yalnızca iş yönetimi erişimi (`tenant.work.access`) olanlar ve projeyi görebilenler alır. Bildirim oluşturulurken görevi görme yetkisi bir kez daha denetlenir.

## Kaç kez

- Her görev, her teslim tarihi için **bir kez** bildirilir (`work_task_overdue_notices`). Teslim tarihi değişip yeni tarih de geçerse yeniden bildirilir.
- Bildirim olayı `work.task.overdue`'dur. Önceliği yüksektir; uygulama içi, e-posta ve push varsayılan açıktır, kişi bildirim tercihlerinden kapatabilir.
- Push metninde görev başlığı yoktur ("Görev gecikti" / "Teslim tarihi geçen bir görev var."). Dokununca mobilde görev ekranı açılır.

## Kişisel veri

- `work_overdue_settings.updated_by` çalışan verisidir; çalışan anonimleştirildiğinde (`AnonymizeWorkRecords`) anonim kullanıcıya taşınır.
- `work_task_overdue_notices` kişisel veri tutmaz; görev silinince kayıtları da silinir.
