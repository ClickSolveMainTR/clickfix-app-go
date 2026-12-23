# İş Yönetimi yetkileri

İş Yönetimi'nde "bu kişi bu projede ne yapabilir?" sorusunun tek cevabı `backend/internal/modules/work/authz` paketidir (TMS-7). Organizasyon izni (`tenant.work.access`) dış kapı olarak kalır; uç önce onu, sonra bu paketi sorar. Varsayılan cevap hayırdır, verilen yetkiler birleşir.

## Kurulum

```go
access, err := authz.New(deps.DB, deps.Queries, deps.Redis, cfg.App.Env)
```

Paket `httpserver` içinde bir kez kurulur (TMS-20). TMS-8 departman yöneticilerini yazana kadar proje modülü soruları `authztemp.New(access)` üzerinden sorar: `tenant.work.admin` izni olan kişi departmanı yönetiyor sayılır. Birim testlerinde `authztest.New()` kullanılır.

## Sormak

```go
ok, err := access.Check(ctx, orgID, authz.User(userID), authz.CanEdit, authz.Object{Type: authz.TypeProject, ID: projectID})
ids, err := access.ListObjects(ctx, orgID, authz.User(userID), authz.CanView, authz.TypeProject)
```

- Hata varsa cevap hayırdır.
- `ListObjects` boş liste dönerse kişi hiçbirini göremez. Listeleme sorgusu `id = ANY(...)` ile süzülür.
- Yanlış ilişki veya tür `authz.ErrInvalid` döner; bu bir kod hatasıdır.

| Sorulan | Kimde var |
| --- | --- |
| proje `can_view` | `viewer`, `editor`, `manager` |
| proje `can_edit` | `editor`, `manager` |
| proje `can_manage` | `manager` |
| departman `can_manage` | departmanın `manager`'ı (kaydı TMS-8 yazacak) |

Proje yetkisi bir kişiye, bir ekibin üyelerine veya bir departmanın üyelerine verilebilir. Departman üyeleri, doğrudan üyeler ile departmandaki ekiplerin üyeleridir. Üst ekibin üyesi alt ekibin yetkisini almaz; miras TMS-8'dedir.

## Yazmak

```go
err := access.Write(ctx, q, orgID, add, remove) // q: çağıranın transaction'ı
err := access.DeleteObject(ctx, q, orgID, project)
```

- `Write`, işlemi yapanın yetkisine **bakmaz**. Çağıran önce `can_manage` sorar.
- Denetim kaydını ve outbox olayını, değişikliği yapan çağıran yazar.
- Kişi, ekip ve departmanın organizasyonda olduğunu `Write` kontrol eder. Projenin organizasyona ait olduğunu çağıran bilir.
- Ekip ve departman üyeliği buraya yazılmaz; `teams`, `team_members` ve `department_members` tablolarından okunur.
- Organizasyondan ayrılan kişinin, silinen ekip ve departmanın kayıtlarını veritabanı siler. Silinen projeninkiler için `DeleteObject` çağrılır.

## Model

`authz/model.fga`, OpenFGA'nın model dilindedir ve kuralların tek kaynağıdır. OpenFGA kurulu değildir; paket dilin `[tür]`, `or` ve `x from y` kısmını okur, kalanını (`but not`, `and`, koşullar) hata sayar.

## Önbellek

Kişinin eriştikleri Redis'te organizasyonun yetki sürümüyle saklanır. Sürüm, yetkiyi etkileyen her değişiklikte aynı commit'te artar (`work_authz_versions`, migration 000250). Değişikliği API, SCIM veya onboarding yapmış olabilir; çağıranın temizlemesi gereken bir şey yoktur. Redis kapalıysa cevap veritabanından gelir.
