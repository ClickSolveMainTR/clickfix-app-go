# Görevler ve alt görevler

TMS-22. Kod: `usecase/tasks.go`, `usecase/task_move.go`; tablolar: `work_tasks`, `work_task_labels` (migration 000262).

## Kurallar

- Görev bir projeye aittir. Kodu proje anahtarı ve sıra numarasıdır (`MOB-123`). Numara, proje kilitliyken verilir; silinen görevin numarası yeniden kullanılmaz.
- Projede bir görev açıldıktan sonra proje anahtarı değişmez (`409 PROJECT_KEY_LOCKED`).
- Alt görev, üst görevi (`parent`) olan görevdir. Derinlik sınırı yoktur, üst görev aynı projededir. Görev kendisinin veya kendi alt görevinin altına giremez.
- Statü, öncelik ve etiketler projenin geçerli listesinden gelir ([yapilandirma.md](yapilandirma.md)). Yeni görev ilk `todo` statüsüyle ve varsayılan öncelikle başlar.
- Tek atanan vardır ve projeyi görebilmelidir. Şirketten ayrılan kişinin görevleri atanmamış olur.
- Başlangıç ve bitiş tarihi isteğe bağlıdır; bitiş başlangıçtan önce olamaz.
- Projede `label_required` açıksa yeni görev en az bir etiket ister ve son etiket kaldırılamaz. Etiketsiz eski görevler düzenlenebilir. Başta kapalıdır.
- Silinen görevin alt görevleri de silinir. Kayıtlar veritabanında kalır (`deleted_at`).
- Arşivli projede görevler salt okunurdur.

## Bağımlılıklar

TMS-23. Kod: `usecase/task_dependencies.go`; tablo: `work_task_dependencies` (migration 000264).

- Bir görev, aynı projedeki başka bir görevi engeller (`blocks`) veya onu bekler (`blocked_by`). İkisi aynı kaydın iki yönüdür; iki görev arasında en çok bir kayıt vardır.
- Döngü oluşturan bağımlılık reddedilir (`400`, kod `cycle`); arada başka görevler olsa da. Kontrol proje kilitliyken yapılır, aynı anda gelen iki istek döngü kuramaz.
- Bitmiş veya iptal edilmiş görev artık engellemez. `open_blockers`, beklenen açık görevlerin sayısıdır.
- Engelli görev ilerletilince (`todo` → `in_progress` → `in_review` → `done` yönünde) `409 WORK_TASK_BLOCKED` döner ve açık görevler `error.details` içindedir. Bu bir uyarıdır: istek `ignore_blockers: true` ile tekrarlanırsa geçer. Geri almak, iptal etmek ve aynı kategoride kalmak uyarı vermez.
- Statü listesi değiştiği için taşınan görevlerde uyarı verilmez.
- Silinen görevin bağımlılıkları da silinir.
- Bağımlılık, görevin `version` değerini değiştirmez.

## Yorumlar

TMS-24. Kod: `usecase/task_comments.go`; tablolar: `work_comments`, `work_comment_mentions`, `work_comment_edits` (migration 000270).

- Görevi görebilen herkes yorumları okur ve yorum yazar; bahsedilen kişi yalnız görüntüleyici olsa da cevap verebilir.
- Yorumu yalnız yazan düzenler. Yazan veya projede `can_manage` sahibi siler.
- Metin Markdown'dır, en çok 10.000 karakterdir. Süre sınırı yoktur.
- Her düzenlemede eski metin saklanır; geçmişi görevi görebilen herkes okur. Yorum silinince geçmişi de silinir.
- Bahsedilenler `mention_uuids` ile gönderilir (en çok 50). Metindeki `@Ad Soyad` yalnız görünüştür, sunucu metinden kişi çıkarmaz.
- Görevi göremeyen kişiden bahsedilemez (`400`, kod `no_access`). Bu kontrol yalnız yeni eklenenler içindir.
- Bildirim bahsedilenlere gider, yazana gitmez. Düzenlemede yalnız yeni eklenen kişiler bildirim alır. Gizli projede bildirim yorum metnini taşımaz.
- Yorum, görevin `version` değerini değiştirmez. Arşivli projede yorumlar salt okunurdur.

## Uçlar

| Uç | Kim |
| --- | --- |
| `GET /v1/work/projects/{uuid}/tasks` | Projeyi görebilen |
| `POST /v1/work/projects/{uuid}/tasks` | Projede `can_edit` |
| `GET /v1/work/tasks/{uuid}` | Projeyi görebilen |
| `PATCH`, `DELETE /v1/work/tasks/{uuid}` | Projede `can_edit` |
| `PUT`, `DELETE /v1/work/tasks/{uuid}/dependencies/{task_uuid}` | Projede `can_edit` |
| `GET`, `POST /v1/work/tasks/{uuid}/comments` | Projeyi görebilen |
| `PATCH /v1/work/tasks/{uuid}/comments/{comment_uuid}` | Yorumu yazan |
| `DELETE /v1/work/tasks/{uuid}/comments/{comment_uuid}` | Yorumu yazan veya projede `can_manage` |
| `GET /v1/work/tasks/{uuid}/comments/{comment_uuid}/edits` | Projeyi görebilen |

`PATCH` okunan `version`'ı ister; araya başka değişiklik girdiyse `409 WORK_TASK_CHANGED` döner. `null`, atananı, üst görevi ve tarihleri boşaltır.

## Olaylar

`work.task.created`, `work.task.updated`, `work.task.deleted`; varlık `work_task`. `changed_fields`: `title`, `description`, `status`, `priority`, `labels`, `assignee`, `parent`, `start_date`, `due_date`, `story_points`; bağımlılık değişince bekleyen görevde `blocked_by`, engelleyende `blocks`. Silmede her alt görev kendi olayını yazar. Bildirimler ve canlı görev kanalı görevi `usecase.TaskFacts` ile bulur.

Yorumlar `work.comment.created`, `work.comment.updated` ve `work.comment.deleted` yazar; varlık `work_comment`. `changed_fields`: `body`, `mentions`.

Denetim defterine ([denetim.md](denetim.md)) `work.tasks.created`, `work.tasks.updated`, `work.tasks.deleted`, `work.tasks.dependency_added`, `work.tasks.dependency_removed`, `work.tasks.comment_added`, `work.tasks.comment_edited` ve `work.tasks.comment_deleted` yazılır. Kayıtta görev kodu, değişen alan adları ve silinen görev sayısı bulunur; başlık, açıklama ve yorum metni yazılmaz.

## Kilit sırası

Görev yazan işlem önce `LockWorkConfigShared`, sonra proje kilidini alır. Liste değiştiren veya projeyi başka departmana geçiren işlem `LockWorkConfig` ile başlar. Böylece bir görev, o sırada kalkan bir statüye yazılamaz.

## Tahmin ölçüsü (TMS-30)

- Ölçü `none`, `story_points` veya `time_tracking` olur. Projede boşsa sahip departmanın varsayılanı geçerlidir, o da yoksa hiçbir şey istenmez.
- `time_tracking` isteyen projede görev, bitmiş en az bir zaman kaydı olmadan `done` kategorisine geçemez, orada açılamaz ve oradayken son kaydı silinemez. Statü listesi değişikliği de kayıtsız görevi `done`a taşıyamaz. `cancelled` serbesttir.
- Bu iki kural `400 WORK_STORY_POINTS_REQUIRED` ve `400 WORK_TIME_REQUIRED` döner.
- `story_points` isteyen projede görev, `story_points` (0-999) girilmeden `done` kategorisine geçemez, orada açılamaz ve oradayken puanı silinemez. Statü listesi değişikliği de puansız görevi `done`a taşıyamaz. `cancelled` serbesttir.
- Ayar açılmadan önce kapanmış görevler düzenlenebilir.
- Proje ayarı `PATCH /v1/work/projects/{uuid}` içindeki `estimation_measure` alanıdır ve `can_manage` ister. Departman varsayılanı `GET`, `PUT /v1/work/departments/{uuid}/estimation` uçlarındadır. Yazmak için departmanda `can_manage` veya `tenant.work.admin` gerekir.

## Zaman takibi (TMS-31)

Kod: `usecase/time.go`; tablo: `work_time_entries` (migration 000272). Zaman takibi her projede açıktır. Tahmin ölçüsü yalnız görev kapatmak için zorunlu olup olmadığını belirler.

- Kayıt zamanlayıcıdan ya da elle girilir. `ended_at` boşsa zamanlayıcı çalışıyordur.
- Bir kişinin organizasyonda en çok bir çalışan zamanlayıcısı olur (`409 WORK_TIMER_RUNNING`).
- Aynı kişinin kayıtları çakışamaz (`409 WORK_TIME_OVERLAP`). Bitişi diğerinin başlangıcına eşit olan kayıt çakışmaz.
- Elle girilen veya saati düzeltilen kayıt en çok 24 saattir ve gelecekte olamaz. Unutulan zamanlayıcı durdurulunca daha uzun olabilir, sonradan düzeltilir.
- Kişi kendi kaydını projede `can_edit` ile, başkasının kaydını `can_manage` ile düzeltir ve siler. Silinen kayıt veritabanından da silinir, izi denetim defterinde kalır.
- Arşivli projede kayıt eklenmez, düzeltilmez, silinmez. Çalışan zamanlayıcı her durumda durdurulabilir.
- Görev silinince zamanlayıcıları durur ve süresi toplamlardan çıkar.
- Toplamlar yalnız bitmiş kayıtların saniyeleridir.

| Uç | Kim |
| --- | --- |
| `GET /v1/work/projects/{uuid}/time`, `GET /v1/work/tasks/{uuid}/time` | Projeyi görebilen |
| `POST /v1/work/tasks/{uuid}/time`, `POST /v1/work/tasks/{uuid}/timer` | Projede `can_edit` |
| `GET /v1/work/timer`, `POST /v1/work/timer/stop` | Zamanlayıcının sahibi |
| `PATCH`, `DELETE /v1/work/time-entries/{uuid}` | Kaydın sahibi (`can_edit`) veya `can_manage` |

Olaylar `work.time_entry.created`, `work.time_entry.updated`, `work.time_entry.deleted`; varlık `work_time_entry`. Denetim defterine `work.time_entries.created`, `.updated`, `.deleted` yazılır. Not alanı olaya ve deftere yazılmaz.
