# Görevler ve alt görevler

TMS-22. Kod: `usecase/tasks.go`, `usecase/task_move.go`; tablolar: `work_tasks`, `work_task_labels` (migration 000262).

## Kurallar

- Görev bir projeye aittir. Kodu proje anahtarı ve sıra numarasıdır (`MOB-123`). Numara, proje kilitliyken verilir; silinen görevin numarası yeniden kullanılmaz.
- Projede bir görev açıldıktan sonra proje anahtarı değişmez (`409 PROJECT_KEY_LOCKED`).
- Alt görev, üst görevi (`parent`) olan görevdir. Derinlik sınırı yoktur, üst görev aynı projededir. Görev kendisinin veya kendi alt görevinin altına giremez.
- Statü, öncelik ve etiketler projenin geçerli listesinden gelir ([yapilandirma.md](yapilandirma.md)). Yeni görev ilk `todo` statüsüyle ve varsayılan öncelikle başlar.
- Tek atanan vardır ve görevi görebilmelidir. Şirketten ayrılan kişinin görevleri atanmamış olur.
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

## Ekler

TMS-25. Kod: `usecase/task_attachments.go`. Ayrı tablo yoktur: dosyalar ortak `attachments` tablosunda `owner_type = 'work_task'` ile durur; tür, boyut, kota ve virüs kontrolünü `modules/attachments` yapar.

- Dosyayı projede `can_edit` sahibi ekler, görevi görebilen herkes indirir. Yükleyen veya projede `can_manage` sahibi siler. Görevin sevk edildiği departman ekleri indirir, ekleyemez.
- İndirme `signed-url` ile alınan kısa ömürlü bağlantıyla olur (`ATTACHMENT_SIGNED_URL_TTL`, 5 dakika). Bağlantı oturum istemez; süresi dolunca veya dosya silinince çalışmaz.
- Virüslü dosyada yükleyen `422 FILE_REJECTED` alır. Dosya karantinada kalır: listede `quarantined` ile görünür, bağlantısı alınamaz (`409 FILE_QUARANTINED`), silinene kadar kotadan yer.
- Tarayıcı `CLAMD_ADDR` ile açılır. Boşsa dosya taranmadan kabul edilir; doluysa ve tarayıcıya ulaşılamazsa yükleme `503 SCAN_UNAVAILABLE` ile reddedilir. Tarayıcı ortaktır, mesaj ekleri de taranır; orada virüslü dosya saklanmaz.
- `/v1/tenant/attachments` uçları görev eklerini göstermez, çünkü o izin proje gizliliğine bakmaz.
- Görev silinince alt görevleriyle birlikte ekleri de silinir. Arşivli projede ekler salt okunurdur.
- Organizasyonun ek saklama süresi (`attachment_days`) açıksa görev ekleri de o süreyle silinir.

## Detay ekranı ve etkinlik

TMS-29. Ekran: `/work/tasks/{uuid}` (`features/work/components/task-detail-page.tsx`). Etkinlik: `usecase/task_activity.go`.

- Alanlar tek tek, değiştiği anda kaydedilir. Başlık ve açıklama ayrı formdadır; yazarken metni başkası değiştirirse kullanıcı bir kez uyarılır.
- Alt görev ağacında bir dal açılınca yüklenir.
- Sevk edilen departman alt görevleri, bağımlılıkları, üst görevi ve zaman panelini görmez.
- `GET /v1/work/tasks/{uuid}/activity` denetim defterinden okur, görevi görebilen herkese açıktır. Yalnız işlemi, değişen alan adlarını, kişiyi ve zamanı verir; eski ve yeni değerler defterde yoktur. Projeyi göremeyen departmana bağımlılık ve üst görev kayıtları dönmez. Otomasyon kuralının yaptığı değişiklik `automated` ile işaretlidir ([otomasyon.md](otomasyon.md)).
- Görev bildirimleri bu sayfaya götürür.
- Başkasının değişikliği yenilemeden görünür (TMS-17). `work.task_live` tüketicisi görev, yorum ve dosya olaylarında görevin ve üst görevin kanalına `work.task.changed`, proje kanalına `work.tasks.changed` gönderir. Mesaj yalnız kimlik taşır, ekran veriyi kendi yetkisiyle yeniden okur. Detay ekranı proje kanalını da dinler: üst görev, bağımlılıklar ve ağacın alt katları değişince görevi ve açık alt görev listelerini yeniden okur. Sevk edilen departman projeyi görmediği için yalnız görev kanalını dinler. Kopan bağlantı kurulunca da yeniden okunur. Zaman kayıtları canlı yenilenmez.

## Metin editörü

TMS-36. Ekran: `features/work/components/task-editor.tsx` (yazma), `task-markdown.tsx` (gösterme); kurallar: `features/work/lib/task-text.ts`. Kod: `usecase/task_refs.go`; tablo: `work_task_mentions` (migration 000289).

- Açıklama, yorum ve yeni görev penceresi aynı editörü kullanır. Saklanan metin Markdown'dır; eski metinler olduğu gibi açılır ve değiştirilmeden kaydedilirse değişmez.
- `@` kişi, `#` aynı projeden görev önerir. Metne yalnız `@Ad Soyad` ve `MOB-123` yazılır.
- Açıklamada bahsedilenler `mention_uuids` ile gönderilir; kurallar yorumdakiyle aynıdır. Alan gönderilmezse eski kişiler kalır. Bildirim yalnız yeni eklenenlere gider. Aynı işlemde görev kendisine atanan kişi yalnız atama bildirimi alır.
- `GET /v1/work/task-refs?codes=MOB-1,API-2` kodları (en çok 50) göreve çevirir. Görülemeyen görev ile olmayan kod aynı şekilde yanıtta yer almaz; ekranda düz yazı kalır.
- Dosya, görevin ekidir ve aynı yoldan yüklenir (virüs taraması, kota). Metinde `[ad](#file-<uuid>)` olarak durur; tıklanınca kısa ömürlü bağlantı alınır. Vazgeçilen metinde de dosya eklerde kalır. Yeni görev penceresinde görev henüz olmadığı için dosya eklenmez; yalnız yorum yazabilen kişi de ekleyemez.
- Altı çizili ve vurgulu yazı yoktur, Markdown'da karşılığı olmadığı için kaybolurdu.

## Ortak düzenleme

TMS-37. Görev açıklamasını birkaç kişi aynı anda yazar; yorumlar tek kişiliktir. Departman ve proje wikisinin sayfaları da aynı yolla yazılır ([wiki.md](wiki.md)). Servis: `frontend/collab/` (Hocuspocus, compose servisi `collab`); Go: `usecase/drafts.go`, `handler/drafts.go`; ekran: `features/work/lib/live-draft.ts`, `components/live-draft-plugin.tsx`. Tablo: `work_task_drafts` (migration 000292).

- Düzenleyenler ortak bir taslak yazar. Görevin açıklaması ancak biri **Kaydet**'e basınca, her zamanki `PATCH /v1/work/tasks/{uuid}` ile değişir; yetki, denetim, olay ve bahsetme bildirimi aynıdır. Taslağın kendisi denetime ve outbox'a yazılmaz.
- **Kapat** taslağı silmez, sonra açan kaldığı yerden sürdürür. **Taslağı sil** kayıtlı metne döner. Başlık ortak değildir.
- Kayıtlı metin başka yoldan değişirse (API, otomasyon, tek başına düzenleyen) dokunulmamış taslak yeni metni alır. Dokunulmuşsa ilk kaydetme uyarır, ikincisi taslağı geçerli kılar.
- Bağlantı `POST /v1/work/tasks/{uuid}/draft-session` ile alınan bir dakikalık anahtarla kurulur. Servis her bağlantıda Go'ya sorar, açık bağlantıları 30 saniyede bir yeniden sorar; yetkisi biten kişi metinden çıkarılır. İmleçteki adı tarayıcı değil Go verir.
- Servis veritabanına bağlanmaz. Taslağı `/v1/internal/work/drafts/*` uçlarıyla okur ve yazar; bu uçlar `COLLAB_SECRET` ister ve BFF'ten geçmez.
- İlk metni taslağa tek bir tarayıcı yazar, sırayı servis verir. İki tarayıcı birden yazsaydı metin iki kez görünürdü.
- Bağlantı koparsa yazmaya devam edilir, dönünce metinler birleşir. Servise 8 saniyede ulaşılamazsa kişi tek başına düzenler. `COLLAB_SECRET` ve `COLLAB_WS_URL` boşsa özellik kapalıdır.
- Servis tek kopya çalışır: iki kopyadaki kişiler birbirini görmezdi.

## Görev listesi

TMS-26. Ekran: proje sayfasının ilk sekmesi, `/work/projects/{uuid}` (`features/work/components/project-tasks-tab.tsx`). Kod: `usecase/task_bulk.go`, `usecase/task_views.go`; tablo: `work_task_views` (migration 000276).

- `status`, `priority`, `label` ve `assignee` virgülle ayrılmış en çok 50 değer alır. Görev bir filtrenin değerlerinden birine uyarsa o filtreden geçer; bütün filtrelerden geçmesi gerekir. `assignee` ayrıca `me` ve `none` alır.
- `sort` tek alandır, başındaki `-` tersine çevirir. Değeri boş görevler iki yönde de sonda kalır. Verilmezse en yeni görev üsttedir.
- Görünüm, filtreleri ve sıralamayı saklar. Projeyi gören herkes kendine görünüm kaydeder. Ortak görünümü herkes görür; onu `can_edit_settings` sahibi ekler, değiştirir ve siler.
- Kişisel görünümü proje yöneticisi de göremez; kişi şirketten ayrılınca silinir. Kişisel görünümde olay ve denetim kaydı yoktur. Ortak görünümün değişmesi projenin değişmesidir: `work.project.updated` (`changed_fields`: `task_views`) ve `work.projects.task_view_created`, `.task_view_updated`, `.task_view_deleted`.
- Görünümdeki statü sonradan kaldırıldıysa ekran o değeri yok sayar.
- Toplu işlem en çok 100 görevin statüsünü, önceliğini veya atananını değiştirir. Her görev ayrı ayrı ve tek görev kurallarıyla değişir; biri değişemezse diğerleri değişir. Değişemeyenler nedeniyle `failed` içinde döner. Her görev kendi olayını ve denetim kaydını yazar.
- Seçilenler birbirini bekliyorsa sırası önemli değildir: hepsi birlikte kapatılabilir.
- Toplu işlem `bulkengine` kullanmaz: o motor platform izinleriyle çalışır, organizasyonu ve seçilen değeri taşımaz. Geri alma yoktur.
- Seçim yalnız ekrandaki sayfa içindir.

## Pano (Kanban)

TMS-27. Ekran: görev listesinin "Pano" görünümü (`features/work/components/task-board.tsx`, `lib/task-board.ts`). Ayrı uç ve tablo yoktur: her sütun `GET /v1/work/projects/{uuid}/tasks` ucunu kendi `status` değeriyle okur, taşıma `PATCH /v1/work/tasks/{uuid}` ile olur.

- Projenin her statüsü bir sütundur. Arama, filtreler, sıralama ve kayıtlı görünümler listeyle ortaktır; statü filtresi yalnız seçilen sütunları bırakır. Liste ya da pano seçimi tarayıcıda saklanır, görünüme yazılmaz.
- Sütunlar 20'şer kart yükler. Sütun başındaki sayı, yüklenmeyenlerle birlikte bütün görevlerdir.
- Kartlar elle dizilmez, seçilen sıraya göre durur. Sıra seçilmediyse son güncellenen üsttedir; böylece taşınan kart yeni sütunun başında kalır.
- Kart, sunucu cevap vermeden yeni sütunda görünür. Reddedilirse hemen geri döner. Beklediği görevler bitmemişse kullanıcıya sorulur; vazgeçerse kart geri döner.
- Dokunmatik ekranda kart basılı tutularak sürüklenir. Karttaki statü menüsü, klavye ve ekran okuyucu için sürüklemenin karşılığıdır.
- `can_edit` olmayan kişi ve arşivli proje için pano salt okunurdur.
- Sütunların sorgu anahtarı listeyle aynı ön eki taşır (`tasks`, `list`, proje). Projenin canlı kanalı bu ön eki yenileyince pano da yenilenir.

## Sevk

TMS-61. Kod: `usecase/task_dispatches.go`; tablo: `work_task_dispatches` (migration 000271).

- Görev, kopyalanmadan başka departmanlara sevk edilir. Aynı anda birden çok departmanda olabilir; projenin sahip departmanına sevk edilmez.
- Sevk etmek için projede kalıcı `can_edit` ve `can_manage_members` birlikte gerekir, çünkü sevk proje dışındakilere bitiş tarihi olmayan bir erişim verir. Geri çekmek için aynı iki yetkinin süreli olanı da yeter. Alıcı görevi iade edemez.
- Departmanın üyeleri (doğrudan ve ekipler üzerinden) yalnız o görevi görür; alt görevleri ve projeyi görmez. Yorumların **hepsini**, sevkten öncekileri de okurlar.
- Alıcı yalnız statüyü, atananı ve `story_points`'i değiştirir ve yorum yazar; başka alan `403` döner. Tahmin ölçüsü kuralı onlar için de geçerlidir.
- Projeyi göremeyen alıcıya (`via_dispatch`) `parent`, `subtasks`, `open_blockers`, `blocked_by` ve `blocks` boş gelir, `409 WORK_TASK_BLOCKED` hangi görevlerin beklendiğini söylemez. Seçebileceği statüler `statuses` alanındadır. Göreve başka görevlerden bilgi ekleyen yeni kod bunu da gizlemelidir.
- Görev bitince, iptal edilince veya silinince sevk kalıcı olarak biter; görev yeniden açılırsa tekrar sevk edilir. Bunu veritabanı yapar, çünkü statü listesi değişince de görev kapanabilir. Atanan kişi kalır.
- Geri çekmede, görevi artık göremeyen atanan görevden düşer.
- Gizli projede sevk yapılmaz (`409 WORK_PROJECT_PRIVATE`). Proje sonradan gizli yapılırsa sevkler durur, gizlilik kalkınca geri gelir. Kapalı görev sevk edilmez (`409 WORK_TASK_CLOSED`).
- Açık sevk, departmana üye eklemeyi sınırlar ([yetki.md](yetki.md#ekip-ve-departman-üyeliği)).

Görevi görme yetkisi soran yeni kod projeyi tek başına sormaz: usecase içinde `Tasks.load` veya `Tasks.open`, dışında `TaskFacts.CanView` kullanılır.

## Uçlar

| Uç | Kim |
| --- | --- |
| `GET /v1/work/projects/{uuid}/tasks` | Projeyi görebilen |
| `POST /v1/work/projects/{uuid}/tasks` | Projede `can_edit` |
| `POST /v1/work/projects/{uuid}/tasks/bulk` | Projede `can_edit` |
| `GET`, `POST /v1/work/projects/{uuid}/task-views` | Projeyi görebilen; ortak görünüm eklemek için `can_edit_settings` |
| `PATCH`, `DELETE /v1/work/projects/{uuid}/task-views/{view_uuid}` | Görünümün sahibi; ortaksa `can_edit_settings` |
| `GET /v1/work/tasks/{uuid}` | Projeyi görebilen veya görevin sevk edildiği departmanın üyesi |
| `PATCH /v1/work/tasks/{uuid}` | Projede `can_edit`; sevk edilen departman üç alanı değiştirir |
| `DELETE /v1/work/tasks/{uuid}` | Projede `can_edit` |
| `POST /v1/work/tasks/{uuid}/draft-session` | Projede `can_edit` |
| `PUT /v1/work/tasks/{uuid}/dispatches/{department_uuid}` | Projede kalıcı `can_edit` ve `can_manage_members` |
| `DELETE /v1/work/tasks/{uuid}/dispatches/{department_uuid}` | Projede `can_edit` ve `can_manage_members` |
| `GET /v1/work/dispatched-tasks` | Herkes; yalnız kendi departmanlarına sevk edilenler döner |
| `GET /v1/work/my-tasks` | Herkes; yalnız kendisine atanan ve görebildiği görevler döner (CF-289): görebildiği projelerdeki ve departmanına sevk edilenler. Arşivlenmiş projeler hariç; `category` yoksa yalnız açık görevler, en yakın son tarih önce |
| `PUT`, `DELETE /v1/work/tasks/{uuid}/dependencies/{task_uuid}` | Projede `can_edit` |
| `GET`, `POST /v1/work/tasks/{uuid}/comments` | Görevi görebilen |
| `PATCH /v1/work/tasks/{uuid}/comments/{comment_uuid}` | Yorumu yazan |
| `DELETE /v1/work/tasks/{uuid}/comments/{comment_uuid}` | Yorumu yazan veya projede `can_manage` |
| `GET /v1/work/tasks/{uuid}/comments/{comment_uuid}/edits` | Görevi görebilen |
| `GET /v1/work/tasks/{uuid}/activity` | Görevi görebilen |
| `GET /v1/work/tasks/{uuid}/attachments` | Görevi görebilen |
| `POST /v1/work/tasks/{uuid}/attachments` | Projede `can_edit` |
| `POST /v1/work/tasks/{uuid}/attachments/{attachment_uuid}/signed-url` | Görevi görebilen |
| `DELETE /v1/work/tasks/{uuid}/attachments/{attachment_uuid}` | Yükleyen veya projede `can_manage` |

`PATCH` okunan `version`'ı ister; araya başka değişiklik girdiyse `409 WORK_TASK_CHANGED` döner. `null`, atananı, üst görevi ve tarihleri boşaltır.

## Olaylar

`work.task.created`, `work.task.updated`, `work.task.deleted`; varlık `work_task`. `changed_fields`: `title`, `description`, `status`, `priority`, `labels`, `assignee`, `parent`, `start_date`, `due_date`, `story_points`, `mentions`; bağımlılık değişince bekleyen görevde `blocked_by`, engelleyende `blocks`; sevkte ve geri çekmede `dispatches`. Silmede her alt görev kendi olayını yazar. Bildirimler ve canlı görev kanalı görevi `usecase.TaskFacts` ile bulur. Arama indeksi de bu olayları izler ([yetki.md](yetki.md#arama)); göreve toplu yazan yeni kod her görev için olay yazmazsa indeks eski kalır.

Yorumlar `work.comment.created`, `work.comment.updated` ve `work.comment.deleted` yazar; varlık `work_comment`. `changed_fields`: `body`, `mentions`.

Ekler `work.attachment.created`, `work.attachment.quarantined` ve `work.attachment.deleted` yazar; varlık `work_attachment`. Dosya adı taşınmaz.

Denetim defterine ([denetim.md](denetim.md)) `work.tasks.created`, `work.tasks.updated`, `work.tasks.deleted`, `work.tasks.dependency_added`, `work.tasks.dependency_removed`, `work.tasks.dispatched`, `work.tasks.dispatch_withdrawn`, `work.tasks.comment_added`, `work.tasks.comment_edited`, `work.tasks.comment_deleted`, `work.tasks.attachment_added`, `work.tasks.attachment_quarantined` ve `work.tasks.attachment_deleted` yazılır. Kayıtta görev kodu, değişen alan adları ve silinen görev sayısı bulunur; başlık, açıklama, yorum metni ve dosya adı yazılmaz.

## Kilit sırası

Görev yazan işlem önce `LockWorkConfigShared`, sonra proje kilidini alır. Liste değiştiren veya projeyi başka departmana geçiren işlem `LockWorkConfig` ile başlar. Böylece bir görev, o sırada kalkan bir statüye yazılamaz.

## Tahmin ölçüsü (TMS-30)

- Ölçü `none`, `story_points` veya `time_tracking` olur. Projede boşsa sahip departmanın varsayılanı geçerlidir, o da yoksa hiçbir şey istenmez.
- `time_tracking` isteyen projede görev, bitmiş en az bir zaman kaydı olmadan `done` kategorisine geçemez, orada açılamaz ve oradayken son kaydı silinemez. Statü listesi değişikliği de kayıtsız görevi `done`a taşıyamaz. `cancelled` serbesttir.
- Bu iki kural `400 WORK_STORY_POINTS_REQUIRED` ve `400 WORK_TIME_REQUIRED` döner.
- `story_points` isteyen projede görev, `story_points` (0-999) girilmeden `done` kategorisine geçemez, orada açılamaz ve oradayken puanı silinemez. Statü listesi değişikliği de puansız görevi `done`a taşıyamaz. `cancelled` serbesttir.
- Ayar açılmadan önce kapanmış görevler düzenlenebilir.
- Proje ayarı `PATCH /v1/work/projects/{uuid}` içindeki `estimation_measure` alanıdır ve `can_manage` ister. Departman varsayılanı `GET`, `PUT /v1/work/departments/{uuid}/estimation` uçlarındadır. Yazmak için departmanda `can_manage` veya `tenant.work.admin` gerekir.

## Özet (TMS-73)

Görev detayındaki "Özetle" butonu başlığı, açıklamayı ve yorumları AI ile özetler. Kurallar ve uç: [ai.md](ai.md#özet-tms-73).

## Tahmin önerisi (TMS-75)

Kod: `usecase/estimate_suggestion.go`; ekran: görev oluşturma penceresi (`estimate-suggestion.tsx`).

- "Tahmin öner" butonu, projedeki benzer bitmiş görevlere bakıp yeni görev için bir tahmin gösterir. `story_points` ölçüsündeki projede story point, diğerlerinde çalışma süresi önerilir.
- Benzer görevleri AI seçer, en çok 5. Değeri AI üretmez: seçilen görevlerin gerçek değerlerinin ortancasıdır (iki ortanca varsa büyüğü).
- Geçmiş, aynı projede `done` kategorisindeki, değeri olan en yeni 100 görevdir. 3'ten azsa AI çağrılmaz (`not_enough_history`). Hiçbiri benzemiyorsa `no_similar` döner.
- Süre, görevde herkesin çalıştığı toplam süredir; teslim tarihi değildir. Görevde tahmini süre alanı yoktur, bu yüzden yalnız gösterilir.
- Hiçbir şey kaydedilmez, denetim ve olay kaydı yoktur. Puanı kullanıcı "Uygula" ile forma alır.
- Puan adları (5 · Orta) yalnız arayüzdedir: `lib/story-points.ts`.

| Uç | Kim |
| --- | --- |
| `POST /v1/work/projects/{uuid}/estimate-suggestion` | Projede `can_edit`; [AI kuralları](ai.md) da geçerlidir |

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

## Sprintler (TMS-32)

- Sprint bir projeye aittir: ad, hedef, başlangıç ve bitiş günü. Durumu `planned` → `active` → `closed`. Projede aynı anda tek aktif sprint olur (`409 WORK_SPRINT_ACTIVE`).
- Görür: projeyi gören. Görev ekler ve çıkarır: projeyi düzenleyebilen. Açar, başlatır, kapatır, siler: proje yöneticisi.
- Görev aynı anda tek sprinttedir. Kapanmış sprinte görev eklenmez.
- Kapanışta bitmemiş görevler (`done` ve `cancelled` dışındakiler) `next_sprint_uuid` verilen sprinte, verilmezse başlangıcı en erken planlanmış sprinte taşınır. Planlanmış sprint yoksa `409 WORK_SPRINT_NO_NEXT`. `to_backlog` ile sprintsiz bırakılır. Kapanan sprint yeniden açılmaz.
- Yalnız planlanmış sprint silinir, görevleri sprintsiz kalır.
- Burndown `work_sprint_log` tablosundan hesaplanır. `work_tasks` tetikleyicisi sprint, statü, story point ve silme değişikliklerini yazar. Günler UTC günüdür, gelecek günler dönmez, kapanış anı ve sonrası sayılmaz. İptal edilen görev kapsamdan düşer. Story point ölçülü projede puan, diğerlerinde görev sayısı gösterilir.
- Bir statünün kategorisini sonradan değiştirmek eski günlük kayıtlarını değiştirmez.

## Milestone (TMS-33)

- Milestone bir projeye aittir: ad, açıklama ve isteğe bağlı hedef tarih. Ayrı bir durumu yoktur.
- Görev aynı anda tek milestone'dadır ve aynı projenin milestone'una bağlanır. Sprintten bağımsızdır.
- İlerleme saklanmaz, bağlı görevlerden hesaplanır: biten (`done`) / toplam. İptal edilen ve silinen görevler sayılmaz. Proje story point ile ölçülüyorsa puan üzerinden gösterilir, hiç puan yoksa görev sayısına döner.
- Silinen milestone'un görevleri silinmez, bağlantıları kalkar.
- Yetki sprintteki gibidir: projeyi gören görür, düzenleyen görev bağlar, yöneten ekler, değiştirir ve siler.

Uçlar: `GET|POST /v1/work/projects/{uuid}/milestones`, `GET|PATCH|DELETE /v1/work/milestones/{uuid}`, `PUT /v1/work/tasks/{uuid}/milestone`.

## Takvim (TMS-35)

- `GET /v1/work/calendar?from&to[&project_uuid]` görev bitişlerini, sprintleri ve milestone'ları döndürür. `from` dahil, `to` hariç, aralık en fazla 100 gün. Salt okunurdur, olay ve denetim kaydı yazmaz.
- `project_uuid` verilmezse kişinin gördüğü, arşivlenmemiş bütün projeler. Gizlilik proje yetkisinden gelir. Projeyi görmeyene yalnız sevk edilen görev (TMS-61) takvimde çıkmaz.
- İptal edilen ve silinen görevler gösterilmez. En fazla 1000 görev döner, fazlası varsa `truncated` doğrudur.
- Ekran: proje sayfasında "Takvim" sekmesi ve bütün projeler için `/work/calendar`. Ay ve ajanda görünümü ClickFix takviminin bileşenlerini kullanır.

## Hedefler (TMS-34)

- Hedefler organizasyon, departman ya da proje hedefidir ve ağaç halinde durur (en fazla 5 seviye, organizasyonda en fazla 500 hedef). Alt hedef üstünden geniş olamaz. Kapsam ve üst hedef sonradan değişmez.
- İlerleme saklanmaz. Bağlı görevler (bitti 100, diğerleri 0), bağlı milestone'lar (biten görev oranı) ve alt hedefler eşit ağırlıkla ortalanır. İptal edilen ve silinen görevler sayılmaz.
- Organizasyon ve departman hedeflerini iş yönetimini kullanan herkes görür, o kapsamın iş yöneticisi (ya da `tenant.work.admin`) kurar. Proje hedefi projeye bağlıdır: projeyi gören görür, proje yöneticisi kurar.
- Göremediğiniz projelerin bağlantıları listelenmez, yalnız sayısı verilir ve ilerlemeye katılır.
- Uçlar: `/v1/work/goals`. Her değişiklik denetim kaydı ve `work.goal.*` olayı yazar.
