# İş Yönetimi yetkileri

İş Yönetimi'nde "bu kişi bu projede ne yapabilir?" sorusunun tek cevabı `backend/internal/modules/work/authz` paketidir (TMS-7). Organizasyon izni (`tenant.work.access`) dış kapı olarak kalır; uç önce onu, sonra bu paketi sorar. Varsayılan cevap hayırdır, verilen yetkiler birleşir.

## Kurulum

```go
access, err := authz.New(deps.DB, deps.Queries, deps.Redis, cfg.App.Env)
```

`httpserver` içinde bir kez kurulur (`workAccess`); yeni modüller aynı servisi alır. Birim testlerinde `authztest.New()` kullanılır.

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
| `can_view` | `viewer`, `editor`, `manager` |
| `can_edit` | `editor`, `manager` |
| `can_manage` | `manager` |

Üçü de organizasyon, departman, ekip ve proje için sorulabilir; rol o kapsamda ya da üst kapsamda verilmiş olabilir.

## Roller ve kapsamlar

Sistem rolleri `viewer`, `editor` ve `manager`'dır (TMS-8). Rol bir kişiye, bir ekibin üyelerine veya bir departmanın üyelerine verilir. Departman üyeleri, doğrudan üyeler ile departmandaki ekiplerin üyeleridir.

Rol yalnız aşağı doğru miras geçer:

- organizasyon → departman → ekip → alt ekip
- departman → sahibi olduğu projeler

Roller birleşir: alttaki düşük rol, üstten geleni azaltmaz. Projeye katkı veren departman kendiliğinden erişim almaz. Bir ekibin **üyelerine** verilen rol de alt ekibin üyelerine geçmez.

**İş Yönetimi yöneticisi**, kapsamda `can_manage` olan kişidir: orada veya üst kapsamda `manager` rolü vardır. Ekip lideri (`team_members.role = 'lead'`) İş Yönetimi yöneticisi **değildir**, burada yalnız ekip üyesi sayılır. Liderliği `tenant.teams.write` sahibi verebildiği için yetki kaynağı olamaz.

### Rol vermek

`/v1/work/scopes/{organization|department|team}/{uuid}/roles` uçları listeler, verir ve geri alır. Bunun için `tenant.work.access` ile birlikte kapsamda `can_manage` veya `tenant.work.admin` gerekir. `tenant.work.admin` rol verdirir ama projeleri kendiliğinden göstermez; sahibi kendine rol verirse bu denetim kaydına düşer. Proje rolleri proje uçlarındadır (TMS-20).

### Ekip ve departman üyeliği

Üyelerine rol verilmiş bir ekibe girmek o rolü almak demektir. Bu yüzden üyelere rol verilmişse, uçların kendi izinlerine (`tenant.teams.write`, `tenant.departments.write`) ek olarak şu aranır; yoksa 403 döner:

- Kişi hem ekibi veya departmanı hem de **üyelerin rol aldığı her nesneyi** (proje, ekip, departman) yönetmelidir: hepsinde `can_manage`.
- Üyelere organizasyon genelinde bir rol verilmişse işlemi yalnız owner veya `tenant.work.admin` sahibi yapabilir; organizasyondaki `manager` rolü yetmez.
- Owner ve `tenant.work.admin` sahibi her durumda yapabilir.
- Kişinin kendini eklemesi de aynı kurala tabidir.

Örnek: Destek ekibinin üyelerine bir projede `editor` verilmiş olsun. Yalnız ekibi yöneten kişi, projeyi yönetmiyorsa ne kendini ne başkasını ekibe ekleyebilir. Böylece kimse yönetmediği bir yetkiyi alamaz ve dağıtamaz.

| İşlem | Üyelerine rol verilmiş mi diye bakılan | `can_manage` aranan kapsam |
| --- | --- | --- |
| Ekibe üye ekleme, ekip içi rolü değiştirme | ekip, üst ekipleri, departmanı | ekip ve rollerin nesneleri |
| Departmana doğrudan üye ekleme | departman | departman ve rollerin nesneleri |
| Ekibi taşıma (ekip veya departman formundan) | ekip ve alt ekipleri; hedef üst ekip zinciri ve departman | taşınan ekip; hedef ve hedefteki rollerin nesneleri |
| Ekip oluşturma | hedef üst ekip zinciri ve departman | hedef ve rollerin nesneleri |

Üye çıkarma ve SCIM bu kurala tabi değildir. Yalnız yöneticisi olan veya proje sahibi olan departman kurala girmez, çünkü üyeleri bundan yetki almaz. Kural geriye dönük değildir: rol verildiğinde ekipte olan herkes rolü alır; rol listesindeki `member_count` bunu gösterir.

Üyelik yazan yeni kod `authz.MayAddMembers` ve `authz.MayMoveTeam`'i aynı transaction'da çağırır.

## Yazmak

```go
err := access.Write(ctx, q, orgID, add, remove) // q: çağıranın transaction'ı
err := access.DeleteObject(ctx, q, orgID, project)
```

- `Write`, işlemi yapanın yetkisine **bakmaz**. Çağıran önce `can_manage` sorar.
- Denetim kaydını ve outbox olayını, değişikliği yapan çağıran yazar.
- Kişi, ekip ve departmanın organizasyonda olduğunu `Write` kontrol eder. Projenin organizasyona ait olduğunu çağıran bilir.
- Ekip ve departman yapısı buraya yazılmaz; `teams`, `team_members`, `departments` ve `department_members` tablolarından okunur.
- Proje, sahip departmanına `authz.Parent` ile bağlanır. Proje oluşturan kod bunu aynı transaction'da yazar, sahip değişince eskisini siler; yoksa departman rolleri projeye ulaşmaz:

```go
authz.Tuple{Object: project, Relation: authz.Parent, Subject: authz.Subject{Type: authz.TypeDepartment, ID: departmentID}}
```

- Organizasyondan ayrılan kişinin, silinen ekip ve departmanın kayıtlarını veritabanı siler. Silinen projeninkiler için `DeleteObject` çağrılır.

## Model

`authz/model.fga`, OpenFGA'nın model dilindedir ve kuralların tek kaynağıdır. OpenFGA kurulu değildir; paket dilin `[tür]`, `or` ve `x from y` kısmını okur, kalanını (`but not`, `and`, koşullar) hata sayar.

## Önbellek

Kişinin eriştikleri Redis'te organizasyonun yetki sürümüyle saklanır. Sürüm, yetkiyi etkileyen her değişiklikte aynı commit'te artar (`work_authz_versions`, migration 000250). Değişikliği API, SCIM veya onboarding yapmış olabilir; çağıranın temizlemesi gereken bir şey yoktur. Redis kapalıysa cevap veritabanından gelir.
