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

## Uçlar

| Uç | Kim |
| --- | --- |
| `GET /v1/work/projects/{uuid}/tasks` | Projeyi görebilen |
| `POST /v1/work/projects/{uuid}/tasks` | Projede `can_edit` |
| `GET /v1/work/tasks/{uuid}` | Projeyi görebilen |
| `PATCH`, `DELETE /v1/work/tasks/{uuid}` | Projede `can_edit` |

`PATCH` okunan `version`'ı ister; araya başka değişiklik girdiyse `409 WORK_TASK_CHANGED` döner. `null`, atananı, üst görevi ve tarihleri boşaltır.

## Olaylar

`work.task.created`, `work.task.updated`, `work.task.deleted`; varlık `work_task`. `changed_fields`: `title`, `description`, `status`, `priority`, `labels`, `assignee`, `parent`, `start_date`, `due_date`. Silmede her alt görev kendi olayını yazar. Bildirimler ve canlı görev kanalı görevi `usecase.TaskFacts` ile bulur.

Denetim defterine ([denetim.md](denetim.md)) `work.tasks.created`, `work.tasks.updated` ve `work.tasks.deleted` yazılır. Kayıtta görev kodu, değişen alan adları ve silinen görev sayısı bulunur; başlık ve açıklama yazılmaz.

Denetim defterine ([denetim.md](denetim.md)) `work.tasks.created`, `work.tasks.updated` ve `work.tasks.deleted` yazılır. Kayıtta görev kodu, değişen alan adları ve silinen görev sayısı bulunur; başlık ve açıklama yazılmaz.

## Kilit sırası

Görev yazan işlem önce `LockWorkConfigShared`, sonra proje kilidini alır. Liste değiştiren veya projeyi başka departmana geçiren işlem `LockWorkConfig` ile başlar. Böylece bir görev, o sırada kalkan bir statüye yazılamaz.
