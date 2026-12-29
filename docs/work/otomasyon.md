# Görev otomasyonu (TMS-28)

Kural "şu olunca, şu durumda, şunu yap" der. Örnek: "Hata" etiketi eklenince görevi Selin'e ata.

Yeni bir motor yoktur. Kurallar gelen kutusu otomasyonunun tablolarında (`automation_rules`, `automation_executions`) durur; koşul ağacı, tekrar koruması ve döngü koruması oradandır (`modules/automation/usecase`). Göreve ait kısım `modules/work/usecase/automations.go` (yönetim) ve `automation_run.go` (çalışma) dosyalarındadır. Tetikleyicisi `work.` ile başlayan kural gelen kutusu otomasyonunun hiçbir ekranında ve ucunda görünmez.

## Kapsam ve yetki

- Kural ya bir projeye ya da bir departmana aittir. Departman kuralı, departmanın sahibi olduğu bütün projelerde çalışır.
- Kuralı o projeyi ya da departmanı yöneten (`can_manage`) görür, ekler, değiştirir ve siler. `tenant.work.admin` tek başına yetmez: kural sahibinin yetkisiyle çalışır, bu izin ise görev üzerinde yetki vermez.
- Kural, **son kaydeden kişinin** adına ve yetkisiyle çalışır. O kişi organizasyondan ayrılırsa veya yöneticiliği biterse kural durur (`paused`). Başka bir yönetici kuralı kaydedince yeniden çalışır. Açıp kapatmak sahibini değiştirmez.
- Sahibinin göremediği gizli projede departman kuralı çalışmaz ve iz bırakmaz.
- Arşivli projenin kuralları okunur ama değiştirilemez.

## Tetikleyiciler

| Tetikleyici | Ne zaman |
| --- | --- |
| `work.task.created` | Görev oluşturulunca |
| `work.task.updated` | Görevde herhangi bir şey değişince |
| `work.task.status_changed`, `priority_changed`, `dates_changed` | O alan değişince |
| `work.task.label_added` | Etiket eklenince; görev etiketle açılırsa da |
| `work.task.assignee_changed` | Atanan değişince; görev atanmış açılırsa da |
| `work.task.external` | Modül dışında bir olay olunca (aşağıya bakın) |

Tetikleyiciler `work.task.created` ve `work.task.updated` olaylarından çıkarılır, ayrı olay yazılmaz.

## Koşullar ve işler

- Statü, öncelik ve etiket **adıyla** yazılır, uuid'siyle değil. Projenin kendi listesi varsa aynı adlı öğe oradan bulunur; yoksa kural `item_missing` ile biter.
- Değeri olmayan alan (atanan, bitiş tarihi) `not_exists` ile sorulur.
- İşler: kişiye ata, statü, öncelik, etiket ekle, etiket kaldır, yorum yaz, uygulama içi bildirim gönder. Hepsi ekranla aynı use case'ten geçer; böylece yetki, denetim ve olay kuralları aynen geçerlidir.
- Başka işi bekleyen görev kuralla zorla ilerletilmez; `blocked` olarak not edilir ve sonraki işler yapılmaz.
- Koşullar ve işler görevin o anki hâline bakar. Aynı olayda önce çalışan kural görevi değiştirdiyse sonraki kural yeni hâli görür.

## Çalışma geçmişi

- Yalnız koşulu tutan kural kayıt bırakır. Son 20 kayıt `runs` ucundadır.
- Tekrar denemenin işe yaramayacağı nedenler (`blocked`, `forbidden`, `archived`, `item_missing`, `person_no_access`, `estimate_required`, `label_required`, `invalid`) kaydedilir, iş tekrar denenmez. Geçici hatalarda olay yeniden gelir ve kural kaldığı işten devam eder.
- Kuralın yaptığı değişiklik görev etkinliğinde "otomasyon" olarak görünür. Denetim defterinde kişi kural sahibidir, payload'da `automation_uuid` bulunur.

## Döngü koruması

Kuralın yaptığı değişikliğin olayı, o ana kadar çalışan kuralların listesini taşır (`_automation_trace`). Listedeki kural aynı zincirde bir daha çalışmaz; zincir en çok `MaxTrace` kural uzunluğundadır.

## Dış olay bağlamak

Git gibi bir entegrasyon kendi kaydının transaction'ında şunu çağırır:

```go
usecase.ExternalTaskEvent(ctx, q, task, "github", "pull_request.merged")
```

Kural bunu `external.source` ve `external.name` koşullarıyla tanır. Görevin, entegrasyonun bağlı olduğu projede olduğunu çağıran kontrol eder.

### Git (TMS-56)

Projeye bağlı depodan `branch.created`, `pull_request.opened` ve `pull_request.merged` gelir (`external.source` = `github`). İlk depo bağlanınca, projeyi yöneten biri bağladıysa ve projede dış olay kuralı yoksa üç kural eklenir: dal açılınca yapılacak görev devam ediyor olur, PR açılınca incelemede, PR birleşince bitti. Sıradan kurallardır; Otomasyon sekmesinden değiştirilir, kapatılır veya silinir.

## Uçlar

| Uç | Ne yapar |
| --- | --- |
| `GET`, `POST /v1/work/scopes/{project\|department}/{uuid}/automations` | Listeler (projede departmanın kurallarıyla), ekler; kapsam başına en çok 50 |
| `PUT`, `PATCH`, `DELETE /v1/work/automations/{uuid}` | Değiştirir (sahibi çağıran olur), açar veya kapatır, siler |
| `GET /v1/work/automations/{uuid}/runs` | Son 20 çalışma |

Ekran: proje sayfasındaki **Otomasyon** sekmesi ve İş Yönetimi ayarlarında seçili departmanın kartı (`features/work/components/automations-card.tsx`).
