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

Üçü de organizasyon, departman, ekip ve proje için sorulabilir; rol o kapsamda ya da üst kapsamda verilmiş olabilir. `can_manage`'ın özel rolle tek tek verilebilen parçaları aşağıdaki "Özel roller" bölümündedir.

## Roller ve kapsamlar

Sistem rolleri `viewer`, `editor` ve `manager`'dır (TMS-8). Rol bir kişiye, bir ekibin üyelerine veya bir departmanın üyelerine verilir. Departman üyeleri, doğrudan üyeler ile departmandaki ekiplerin üyeleridir.

Rol yalnız aşağı doğru miras geçer:

- organizasyon → departman → ekip → alt ekip
- departman → sahibi olduğu projeler

Roller birleşir: alttaki düşük rol, üstten geleni azaltmaz. Projeye katkı veren departman kendiliğinden erişim almaz. Bir ekibin **üyelerine** verilen rol de alt ekibin üyelerine geçmez.

**İş Yönetimi yöneticisi**, kapsamda `can_manage` olan kişidir: orada veya üst kapsamda `manager` rolü vardır. Ekip lideri (`team_members.role = 'lead'`) İş Yönetimi yöneticisi **değildir**, burada yalnız ekip üyesi sayılır. Liderliği `tenant.teams.write` sahibi verebildiği için yetki kaynağı olamaz.

### Rol vermek

`/v1/work/scopes/{organization|department|team}/{uuid}/roles` uçları listeler, verir ve geri alır. Bunun için `tenant.work.access` ile birlikte kapsamda `can_manage_roles` ve verilen (ya da geri alınan) rolün içerdiği her yetki, veya `tenant.work.admin` gerekir. `can_manage` hepsini kapsar. `tenant.work.admin` rol verdirir ama projeleri kendiliğinden göstermez; sahibi kendine rol verirse bu denetim kaydına düşer. Proje rolleri proje uçlarındadır (TMS-20).

### Özel roller

Departmanın kendi rolleri olabilir (TMS-9). Özel rol bir izin listesidir; yalnız ait olduğu departmanda ve o departmanın ekiplerinde verilir. Projeye ancak departmandan miras yoluyla ulaşır, proje üyeliği sistem rolleriyle kalır.

| İzin | Sorulan ilişki | Ne açar |
| --- | --- | --- |
| `view` | `can_view` | Görme; her özel rolde vardır |
| `edit` | `can_edit` | İçerik düzenleme |
| `create_projects` | `can_create_projects` | Departmanda proje açma; açan, yalnız o projenin yöneticisi olur |
| `edit_project_settings` | `can_edit_settings` | Proje adı, açıklaması, ortamları, katkı veren departmanlar |
| `manage_members` | `can_manage_members` | Proje üyeleri |
| `manage_roles` | `can_manage_roles` | Özel rol oluşturma, rol verme ve geri alma |

`can_manage` hepsini kapsar. Gizlilik, arşiv, proje kodu, sahip departman, müşteriler ve yapılandırma (statü, etiket, öncelik) yalnız `can_manage` iledir. Ekip lideri özel rol oluşturamaz; gerekiyorsa ona `manage_roles` izinli bir rol verilir.

**Kimse kendisinde olmayan yetkiyi role ekleyemez, veremez ve geri alamaz** (`tenant.work.admin` hariç):

- Rol oluşturmak: `can_manage_roles` ve roldeki her izin, departmanda **kalıcı** olarak. Eksik izin `permissions.<sıra>` alanında `forbidden` koduyla döner.
- Rol değiştirmek ve silmek: ayrıca rolün eski izinleri ve rolün verilmiş olduğu her kapsam. Ekip başka departmana taşınmış olabilir; rol orada kalır ama artık yalnız geri alınabilir.
- Proje üyesi: `manage_members` sahibi en çok kendi seviyesinde rol verir; daha yüksek roldeki üyeyi değiştiremez ve çıkaramaz.

Kural geriye dönük değildir: rolü oluşturan yetkisini kaybederse rol kalır. Verilmiş rol silinmez (`409 WORK_ROLE_IN_USE`).

Uçlar `/v1/work/departments/{uuid}/roles` ve `/v1/work/roles/{uuid}`'dir. Rol vermek için `/v1/work/scopes/...` ucunda rol adı yerine özel rolün uuid'si yazılır. Yeni izin eklerken `authz/permissions.go`, `authz/model.fga` ve `work_roles` tablosundaki `CHECK` birlikte değişir.

### Süreli yetki

Kapsam rolü ve proje üyeliği süreli verilebilir (TMS-12). `PUT` gövdesine `temporary` eklenir; alan yoksa yetki kalıcıdır:

```json
{ "temporary": { "starts_at": "2027-01-04T09:00:00Z", "expires_at": "2027-01-11T09:00:00Z" } }
```

- İki alan da isteğe bağlıdır. `{ "temporary": {} }` şimdi başlar ve 7 gün sürer. En uzun süre başlangıçtan itibaren 30 gündür.
- Yetki tam zamanında başlar ve biter: her soru veritabanı saatine bakar. `app:work:access-expiry` işi beş dakikada bir süresi dolan kayıtları siler, denetim kaydını (`work.roles.expired`, `work.projects.member_expired`) ve olayı yazar.
- Hesap kapanınca veya devre dışı bırakılınca kişiye verilmiş süreli yetkiler o anda biter; başlamamış olanlar da başlamaz (TMS-5, migration 000259). Hesap yeniden açılırsa geri gelmez. Kalıcı yetkiler durur.
- Süreli yetki yeniden verilince yeni süreyi alır; `temporary` olmadan verilince kalıcı olur. Kalıcı yetki süreliye çevrilmez: `409 WORK_ACCESS_PERMANENT`. Proje üyeliği kişi başına tek kayıt olduğu için bu, rol farklı olsa da geçerlidir.
- **Kimse kendi süresinden uzun yetki veremez.** Süreli yönetici, bitişi kendisininkini aşmayan süreli yetki verebilir ve yetki geri alabilir. Kalıcı sonuç doğuran işleri yapamaz: kalıcı rol vermek, özel rol oluşturmak veya değiştirmek, üyelerine rol verilmiş ekibe üye eklemek, böyle bir ekibi taşımak, proje açmak, projenin sahip departmanını değiştirmek, gizli projeyi açmak (duran kalıcı roller geri gelir), projeye müşteri davet etmek veya daveti yenilemek.
- Projenin son yöneticisi hesabına yalnız kalıcı yöneticiler girer.

Yetki veren yeni kod `Check` yerine `CheckUntil` sorar ve `Grant` ile yazar:

```go
ok, err := access.CheckUntil(ctx, orgID, authz.User(userID), authz.CanManage, object, window.ExpiresAt) // sıfır zaman: kalıcı mı
given, err := access.Grant(ctx, q, orgID, tuple, window)                                             // sıfır Window: kalıcı
```

### Erişim talebi

Erişimi olmayan kişi, bağlantısını (uuid) bildiği projeye süreli erişim isteyebilir (TMS-62). Onay, sıradan bir süreli proje üyeliği açar; bitişi ve temizliği yukarıdaki gibidir. Talep tek başına yetki vermez, yetki sorguları `work_access_requests` tablosunu okumaz.

| Uç | Kim |
| --- | --- |
| `POST /v1/work/projects/{uuid}/access-requests` | `tenant.work.access` sahibi herkes; `viewer` veya `editor`, 1–30 gün (varsayılan 7), gerekçe |
| `GET /v1/work/access-requests?box=mine\|to_decide` | Kendi talepleri veya karar verebilecekleri |
| `POST /v1/work/access-requests/{uuid}/approve`, `/reject` | Projede `can_manage_members` olan; talep edenin kendisi olamaz |
| `POST /v1/work/access-requests/{uuid}/cancel` | Yalnız talep eden |

- **Varlık bilgisi sızmaz.** Kişinin göremediği proje kısıtlı, gizli, arşivde, başka organizasyonda veya hiç yok olsa da cevap aynıdır. Bu yüzden bulunamayan projeye açılan talep de saklanır (`project_id` boş); kimseye bildirim gitmez ve kimse karar veremez, talep eden geri çekene kadar bekler.
- **Süre onay anından başlar.** Onaylayan rolü düşürebilir, süreyi değiştirebilir; kendi rolünü ve süresini aşan yetki veremez.
- **Yenileme** aynı projeye yeni taleptir ve erişim sürerken de açılır; eldeki erişim istenen süreyi zaten karşılıyorsa `409 WORK_ACCESS_ALREADY_HELD` döner. Departmandan gelen süreli erişim de projede böyle uzatılır. Onay, var olan süreli erişimi kısaltamaz ve rolünü düşüremez.
- Kalıcı üye süreli rol isteyemez (`409 WORK_ACCESS_PERMANENT`), çünkü üyelik kişi başına tek kayıttır; rolünü yönetici değiştirir.
- Aynı projeye tek bekleyen talep olur. Talep açmak kişi başına saatte 20 ile sınırlıdır.
- Bildirim en yakın karar verenlere gider: proje yöneticileri, yoksa departman yöneticileri, o da yoksa owner. Bildirim gitmeyen yetkililer de karar verebilir.
- Kişi organizasyondan çıkınca talepleri silinir. Hesabı kapalıyken talepleri listelenmez ve onaylanamaz.
- Gerekçeler olaylara ve denetim kaydına yazılmaz. Talep edene kimin karar verdiği söylenmez.

Ekranlar (TMS-63):

- `/work/approvals` **Onaylar** sayfasıdır; `/work` üstündeki düğmeyle açılır. "Karar bekleyenler" sekmesinde onaylanır veya reddedilir, "Taleplerim" (`?tab=mine`) kendi taleplerini gösterir ve geri çektirir. Bildirimler bu sekmeleri açar.
- Talep, projenin "bulunamadı" ekranından veya proje sayfasındaki "Erişim iste" / "Erişimi uzat" düğmesinden açılır. "Bulunamadı" ekranı projenin var olup olmadığını söylemez.
- Yeni bir onay türü kendi uçlarını ve kartını ekler; kart `work-approvals-page.tsx` içinde aynı sekmelere konur. Ortak bir onay tablosu yoktur.
- MCP onayları (TMS-66, TMS-70) "Karar bekleyenler" sekmesindeki "Yapay zekâ istemcisi istekleri" kartındadır; kişi kendi bağlantısının isteğine karar verir. Ayrıntı: [mcp.md](mcp.md).

### Acil durum erişimi

`tenant.work.break_glass` izni olan kişi, acil bir durumda kendini kısa süreli olarak organizasyonun İş Yönetimi yöneticisi yapabilir (TMS-13). İzin başlangıçta owner ve admin rollerindedir; özel bir role de verilebilir.

- `POST /v1/work/break-glass` açar. Gerekçe (10–500 karakter) ve geçerli bir step-up doğrulaması gerekir (süresi platformun step-up ayarındadır). 60 dakika sürer; 15–240 dakika seçilebilir. Uzatılamaz, bitince yeni gerekçeyle yeniden açılır.
- Gizli projeler kapalı kalır. Süreli yönetici için geçerli sınırlar burada da geçerlidir: kişi kendi süresini aşan yetki veremez.
- `POST /v1/work/break-glass/{uuid}/revoke` erken kapatır. Kişi kendininkini, `tenant.work.admin` sahibi herkesinkini kapatabilir ve listeleyebilir.
- Açılınca diğer `tenant.work.admin` sahiplerine bildirim gider. Açma, kapatma ve bitiş denetim kaydına düşer; arada yapılan değişiklikler işaretlenir ([denetim.md](denetim.md)).
- Hesap kapanınca veya kişi organizasyondan çıkınca o anda biter. Yalnız izin geri alınırsa açık erişim süresi dolana kadar sürer; gerekiyorsa kapatılmalıdır.
- ClickFix destek personeli ve başkası adına açılmış oturum kullanamaz.

Erişim yetki kaydı (tuple) olarak yazılmaz; yetki sorguları açık kaydı `work_break_glass` tablosundan okur. Bu yüzden rol listesinde görünmez ve kişinin mevcut rolünü değiştirmez.

### Sohbet incelemesi

Bir şikâyet veya soruşturmada, üyesi olunmayan bir İş Yönetimi kanalı iki kişinin kararıyla okunabilir (TMS-64). İkisinde de `tenant.work.chat_review` izni gerekir; izin başlangıçta owner ve admin rollerindedir, özel bir role de verilebilir.

- `POST /v1/work/chat-reviews` kanal, tarih aralığı (en çok 90 gün, geleceğe uzanamaz) ve gerekçeyle ister. İzni olan başka aktif üye yoksa talep açılamaz (`409 WORK_CHAT_REVIEW_NO_APPROVER`).
- **Dört göz:** kimse kendi talebine karar veremez. Kural hem kodda hem veritabanındadır (`chk_work_chat_reviews_four_eyes`). Onay step-up doğrulaması ister.
- Erişim onaylandığı anda başlar: varsayılan 24 saat, 1–72 saat. Mesajları **yalnız talep eden** okur, onaylayan okuyamaz. İzin sahibi herkes erken bitirebilir. Süre veritabanı saatiyle kendiliğinden dolar, ayrı iş veya olay yoktur.
- Her sayfa ve her dosya açma denetim kaydına yazılır; yazılamazsa mesaj dönmez ([denetim.md](denetim.md#sohbet-incelemesi)).
- Gizli projelerin kanalları istenemez. Proje sonradan gizli yapılırsa onay da okuma da durur, kanalın adı gizlenir.
- İzin geri alınınca okuma hemen durur. ClickFix destek personeli ve başkası adına açılmış oturum hiçbir uca giremez; yoksa tek kişi iki kişinin yerine geçebilirdi.
- Kanal üyelerine bildirim gitmez. Ekranlar: `/work/approvals` ve salt okunur `/work/chat-reviews/{uuid}`.

Bilinen sınırlar:

- Birebir, grup ve yapay zekâ (`swarm`) sohbetleri kapsam dışıdır.
- Silinen mesajın metni veritabanında da yoktur, yalnız silindiği görünür. Düzenlenen mesajın son hali görünür.
- Proje kanalını, projeyi görebilen herkes incelemesiz ve kayıtsız okuyabilir; buna owner, organizasyon geneli rolü olan ve acil durum erişimi açık olan kişi de girer. İnceleme asıl olarak departman ve ekip kanallarını korur.
- `channel_message_days` süresi dolan mesajlar inceleme açıkken de silinir.
- Hakkında inceleme istenen kişide de izin varsa talep bildirimini o da alır.

### Ekip ve departman üyeliği

Üyelerine rol verilmiş bir ekibe girmek o rolü almak demektir. Bu yüzden üyelere rol verilmişse, uçların kendi izinlerine (`tenant.teams.write`, `tenant.departments.write`) ek olarak şu aranır; yoksa 403 döner:

- Kişi hem ekibi veya departmanı hem de **üyelerin rol aldığı her nesneyi** (proje, ekip, departman) yönetmelidir: hepsinde kalıcı `can_manage`.
- Üyelere organizasyon genelinde bir rol verilmişse işlemi yalnız owner veya `tenant.work.admin` sahibi yapabilir; organizasyondaki `manager` rolü yetmez.
- Owner ve `tenant.work.admin` sahibi her durumda yapabilir.
- Kişinin kendini eklemesi de aynı kurala tabidir.
- Departmana sevk edilmiş açık bir görev (TMS-61) de rol gibi sayılır: üye eklemek için görevin projesini de yönetmek gerekir, proje o sırada gizli olsa bile. Bu yüzden açık sevki olan departmana ve ekiplerine üye eklemek, sevk bitene kadar çoğu zaman owner'a veya `tenant.work.admin` sahibine kalır.

Örnek: Destek ekibinin üyelerine bir projede `editor` verilmiş olsun. Yalnız ekibi yöneten kişi, projeyi yönetmiyorsa ne kendini ne başkasını ekibe ekleyebilir. Böylece kimse yönetmediği bir yetkiyi alamaz ve dağıtamaz.

| İşlem | Üyelerine rol verilmiş mi diye bakılan | `can_manage` aranan kapsam |
| --- | --- | --- |
| Ekibe üye ekleme, ekip içi rolü değiştirme | ekip, üst ekipleri, departmanı | ekip ve rollerin nesneleri |
| Departmana doğrudan üye ekleme | departman | departman ve rollerin nesneleri |
| Ekibi taşıma (ekip veya departman formundan) | ekip ve alt ekipleri; hedef üst ekip zinciri ve departman | taşınan ekip; hedef ve hedefteki rollerin nesneleri |
| Ekip oluşturma | hedef üst ekip zinciri ve departman | hedef ve rollerin nesneleri |

Üye çıkarma ve SCIM bu kurala tabi değildir. Yalnız yöneticisi olan veya proje sahibi olan departman kurala girmez, çünkü üyeleri bundan yetki almaz. Üyelik yine de departman wikisini açar ([wiki.md](wiki.md)). Kural geriye dönük değildir: rol verildiğinde ekipte olan herkes rolü alır; rol listesindeki `member_count` bunu gösterir.

Üyelik yazan yeni kod `authz.MayAddMembers` ve `authz.MayMoveTeam`'i aynı transaction'da çağırır.

## Proje gizliliği

| Seviye | Kim erişir |
| --- | --- |
| `internal` | Organizasyonun bütün üyeleri görür (`can_view`); değiştirmek için `restricted` satırındaki roller gerekir |
| `restricted` | Projede rolü olanlar ve rolü departman ya da organizasyondan miras geçenler |
| `private` | Yalnız projeye kişi olarak eklenenler |

Organizasyon sahibi (owner) her seviyede bütün projeleri görür ve yönetir. Böylece yöneticisi kalmayan gizli projeye yeni yönetici atayabilir.

Bu iki kural kayıt olarak yazılmaz; yetki sorguları `organization_members`, `organization_member_roles` ve `work_projects` tablolarından okur. "Bütün üyeler", dış kapı `tenant.work.access` olduğu için İş Yönetimi kullanıcıları demektir; `Check`'i uç dışında kullanan kod (bildirim, arama) bu izni ayrıca kontrol eder.

Gizli (`private`) projede miras ve ekip/departman üyelerine verilen proje rolleri durur (TMS-10). Kayıtlar silinmez; proje gizlilikten çıkınca yeniden geçerli olur. Bu yüzden üyelerine gizli projede rol verilmiş ekibe üye eklemek yine o projede `can_manage` ister. `tenant.work.admin` sahibi, owner değilse gizli projeye kendiliğinden giremez.

Yetki sorguları gizli projeleri `work_private_projects` tablosundan okur (migration 000252). Bu tabloya elle yazılmaz; `work_projects` üzerindeki trigger (migration 000253, TMS-20) günceller:

```sql
CREATE TRIGGER trg_work_projects_privacy AFTER INSERT OR DELETE OR UPDATE OF privacy ON work_projects
    FOR EACH ROW EXECUTE FUNCTION sync_work_project_privacy();
```

- `authz.Parent` gizli projede de yazılır; yoksa gizlilik kalkınca departman rolleri geri gelmez.
- Kişi olarak eklenmiş `manager`'ı olmayan proje gizli yapılmamalıdır; yoksa projeyi yalnız owner yönetebilir. Proje modülü bunu `409 PROJECT_LAST_MANAGER` ile reddeder.
- Organizasyon sahibi (owner) rol almadan her departmanda proje açabilir. Bunun için rol kaydı yazılmaz: `can_create_projects` sahiplikten türer, sahiplik geçince yetki de geçer. Açtığı proje, diğerleri gibi denetim kaydına düşer.
- Owner dışındaki herkesin, `tenant.work.admin` sahibi dahil, proje açmak için bir departmanda kalıcı `can_create_projects` yetkisi olmalıdır. `tenant.work.admin` sahibi gerekiyorsa `/work/access` sayfasında kendine rol verir.

### Yönetici şirketten ayrılırken

Başka üyesi olan ve arşivde olmayan bir projenin tek kalıcı yöneticisi, yerine kalıcı biri seçilmeden organizasyondan ayrılamaz, çıkarılamaz ve hesabını kapatamaz (`409 PROJECT_MANAGER_REQUIRED`). Süreli yöneticiler sayılmaz (TMS-12). Yanıt projenin adını vermez, çünkü çıkaran kişi projeyi göremiyor olabilir. SCIM ile çıkarma engellenmez; yeni yöneticiyi owner atar. Proje hiçbir durumda silinmez. Kontrol `usecase.Service.MayLeave`'dedir.

## Kim neyi, neden görüyor

`GET /v1/work/members/{userUuid}/access` kişinin görebildiği projeleri, seviyesini (`view`, `edit`, `manage`) ve **bütün** nedenlerini döner (TMS-14):

| `kind` | Neden |
| --- | --- |
| `role` | Projede, sahip departmanda veya organizasyonda rol; kişiye, ekibine veya departmanına verilmiş |
| `internal` | Proje `internal`, kişi organizasyon üyesi |
| `owner` | Organizasyon sahibi |
| `break_glass` | Açık acil durum erişimi |

- `tenant.work.admin` sahibi herkese, diğerleri yalnız kendine bakabilir (`403`).
- Bakan kişinin göremediği gizli proje listede ve `total`'da yer almaz. Ekran bunu her zaman aynı notla söyler. Göremediği `restricted` projeler listelenir.
- `has_module_access` yanlışsa kişide `tenant.work.access` yoktur; rolleri işlemez.
- Cevap `Access.Explain`'den gelir. O da `Check` ile aynı modeli ve aynı süre koşullarını kullanır; kural ikinci kez yazılmaz.

Ekran `/work/access`'tir: "Erişim", "Rol atamaları", "Özel roller" ve "Acil durum" sekmeleri vardır. Sekmeleri ve proje açma düğmesini `GET /v1/work` cevabındaki `can_manage_roles` ve `can_create_projects` açar.

## Üç aylık gözden geçirme

Departman değiştirenin eski yetkisi üzerinde kalabilir. Bu yüzden her çeyrekte yöneticiler üyelerinin neyi görebildiğine bakar (TMS-88). Ekranlar: `/work/approvals` (yöneticinin bekleyenleri), `/work/access-reviews/{uuid}` ve `/work/access?tab=reviews` (yalnız `tenant.work.admin`).

- **Kapalı gelir.** Admin açınca ilk gözden geçirme sıradaki çeyreğin başında (1 Ocak, Nisan, Temmuz, Ekim; UTC) oluşur, 14 gün süresi vardır. Kapatmak açık olanları kapatmaz.
- `app:work:access-reviews` her gün 04.00 UTC'de çalışır (`usecase/access_reviews_run.go`). Çalışmadığı gün aynı çeyrek içinde telafi edilir, atlanan çeyrek sonradan açılmaz. Modülü kapalı organizasyon atlanır.
- Departman başına bir kayıt açılır: doğrudan üyeler ve ekiplerinin üyeleri, `tenant.work.access` izni olan aktif kişiler. Departmanı olmayanlar tek kayıtta toplanır.
- Departmanda `can_manage` olan kendi departmanını, `tenant.work.admin` hepsini inceler; diğerleri `404` alır. Kimse kendini inceleyemez, yapabilecek başka kimse yoksa inceleyebilir. Destek erişimi ve başkası adına açılan oturum inceleyemez.
- Yönetici yalnız kendi görebildiği proje ve rolleri görür. Ekran bunu sabit bir notla söyler, gizli kalanların sayısını vermez. Admin için "Kim neyi, neden görüyor" bölümündeki kural geçerlidir.
- **Hiçbir yetki kendiliğinden silinmez.** Ekrandaki "Kaldır" düğmesi rol ve proje üyeliği uçlarını çağırır; yetki kontrolü, son yönetici koruması ve denetim kaydı onlardadır.
- Durum saklanmaz, satırlardan hesaplanır: herkes incelendiyse `completed`, bitmeden yeni çeyrek geldiyse `missed`, yoksa `open`. Organizasyondan ayrılan kişi kayıttan düşer.

Bilinen sınırlar: hatırlatma ve gecikme bildirimi yoktur. Yönetici, üyesinin başka departmandaki kapalı projelere erişimini göremez; ona admin bakar. Departman silinirse gözden geçirmeleri de silinir, izi denetim kaydında kalır.

## Sevk edilen görevler

Başka departmana sevk edilen görev (TMS-61, [gorevler.md](gorevler.md#sevk)) `authz.TypeTask` türündedir ve yalnız `can_view` sorulur. Kayıt olarak yazılmaz; yetki sorguları açık sevkleri `work_task_dispatches` tablosundan okur, gizli projelerinkini atlar. Projenin görevler üzerindeki yetkisi modelde yoktur: önce proje, sonra görev sorulur. Rol listesinde ve kişinin erişim ekranında (TMS-14) görünmez, görünürlük etiketi de yoktur.

## Müşteriler ve destek portalı

Müşteri bir kullanıcı değil, rehber kaydıdır (`contacts`). Portal hesabı bu kayda bağlıdır (`work_portal_accounts`, TMS-44); müşterinin organizasyon üyeliği, izni ve bu paketteki rolleri yoktur.

- **Hesap:** Kendi kendine kayıt yoktur. `/v1/work/portal-accounts` uçları için `tenant.work.access`, `tenant.work.admin` ve `tenant.contacts.read` gerekir.
- **Giriş:** `/v1/work/portal/{organizasyon}/auth/code` e-postaya kod yollar, `auth/verify` kodu oturuma çevirir. Kod 10 dakika, tek kullanım ve beş deneme için geçerlidir; oturum 30 gün sürer.
- **Oturum:** `Authorization: Portal <token>` ile gönderilir ve yalnız o organizasyonun portalında geçer. Panel uçları bunu, portal uçları da kullanıcı oturumunu kabul etmez.
- **Giriş adresi** hesabın kendisindedir. Rehberdeki adresin değişmesi girişi başka birine taşımaz; adres değişecekse hesap silinip yeniden açılır.
- **Rol:** `own` yalnız kendi talepleri, `all` şirketinin tüm talepleri; başka şirketin talepleri hiç görünmez ([talepler.md](talepler.md#müşteri-portalı)).
- Hesap pasife alınınca, müşteri engellenince veya organizasyon askıya alınınca erişim hemen durur. Müşteri kaydı silinir ya da anonimleştirilirse hesap da silinir; kayıtlar birleştirilirse hesap kalan kayda geçer (onun da hesabı varsa kendi hesabı kalır).

Yeni portal uçları `handler.Portal`'ın `Organization` ve `Authenticate` katmanlarını kullanır; müşteri `handler.PortalCustomer(ctx)` ile okunur.

### Projeye davet

Proje yöneticisi (`can_manage`) müşteriyi e-postayla projeye davet eder (TMS-45). `work_project_customers` satırı kabul edilene kadar davet, sonra müşterinin o projeye erişimidir. Müşterinin projeye erişimi yalnız bu tablodan okunur; yetki kaydı (tuple) yazılmaz, çünkü `Check` panel kullanıcıları içindir.

- **Bağlantı** 7 gün geçerlidir ve bir kez kullanılır; yeniden gönderilince eskisi çalışmaz. Veritabanında yalnız özeti durur.
- **Kabul** etmek hesabı ve gerekirse rehber kaydını açar ama oturum açmaz. Giriş için adrese giden kod yine gerekir; bağlantıyı ele geçiren biri portala giremez.
- **Rol** yalnız o proje içindir: `own` kendi talepleri, `all` şirketinin tüm talepleri. Davetle açılan hesabın kendi rolü `own` olur; organizasyon genelinde `all` rolünü yalnız `tenant.work.admin` sahibi verir. İkisinden biri `all` ise geçerli olan odur.
- Davet, pasif hesabı veya engellenmiş müşteriyi geri açmaz (`409 PORTAL_ACCOUNT_CLOSED`).
- Rehberde adresi eşleşen kayıt kullanılır. Doğrulanmamış web sohbeti ziyaretçisinin kaydı kullanılmaz, çünkü ziyaretçi oraya başkasının adresini yazabilir.
- Projeden çıkarılan müşterinin hesabı ve diğer projeleri kalır. Arşivdeki projeye davet gönderilmez, bekleyen bağlantıları da çalışmaz.

## Görünürlük etiketleri

Arama ve bildirim, kayıt başına `Check` sormadan etiketle süzebilir:

```go
labels, err := access.ObjectLabels(ctx, orgID, project)              // belgeye yazılır
mine, err := access.SubjectLabels(ctx, orgID, authz.User(userID))    // sorgunun filtresi
```

İki listenin ortak etiketi varsa kişi projeyi görür; cevap `Check(can_view)` ile aynıdır. Etiketler `user:5`, `team:3#member`, `department:2#member` ve `department:2#can_view` biçimindedir; `internal` projede ayrıca `organization:1#member`, her projede `organization:1#owner` vardır. Gizli projede yalnız `user:` ve owner etiketi olur. Görev, projesinin etiketlerini taşır.

- Belge; projenin rolleri, sahip departmanı veya gizliliği değişince yeniden indekslenir. Ekip ve departman üyeliği değişince gerekmez.
- Başlamamış süreli rol de etiketlere girer, çünkü başlangıç anında olay yazılmaz.
- İndeks geriden gelebilir. Proje gizli yapıldığı anda eski etiketler hâlâ indekstedir; bu yüzden dönen sonuçlar gösterilmeden veritabanından da kontrol edilir.
- Etiketler iç id taşır, tarayıcıya gönderilmez.
- Sevk edilen görev, projeyi göremeyen departmanın aramasında çıkmaz; "Sevk edilenler" listesinden açılır.

### Arama

`/v1/tenant/search` ve Cmd+K iş kayıtlarını da bulur (TMS-76, TMS-77). İndeksler `modules/work/search`, kimin neyi bulduğu `usecase/search.go` (`SearchAccess`) içindedir.

| İndeks | İçerik | Kim bulur | Güncelleyen |
| --- | --- | --- | --- |
| `work_projects`, `work_tasks` | Kod, başlık, açıklama | Projede `can_view` olanlar | Görev ve proje olayları |
| `work_requests` | Konuşma numarası ve konusu, müşteri adı | Projeyi **ve** konuşmayı gelen kutusunda görenler | `work.request.*`, proje olayları, `conversations.updated` (konu) |
| `work_pages` | Wiki sayfası başlığı ve metni | [wiki.md](wiki.md#kim-görür-kim-yazar) tablosundaki okurlar | `work.page.*`, proje olayları |
| `work_notes` | Kişisel not | Yalnız sahibi | Not kaydedilince doğrudan (notlar olay bırakmaz) |
| `work_messages` | İş kanalı mesajı (DM ve grup sohbeti değil) | Kanalı okuyanlar | `work.channel.message_*` |

Her sorgu iki aşamalıdır:

1. **Etiket süzgeci.** `SearchAccess.Labels` kişinin `SubjectLabels` etiketlerine okuduğu departman wikilerini (`wiki:department:N`) ve kanalları (`channel:<uuid>`) ekler; sorgu `searchengine.LabelFilter` ile atılır. Kanal ve departman wikisi üyeliği sorgu anında okunduğu için üyelik değişince yeniden indeksleme gerekmez.
2. **Son kontrol.** `SearchAccess.Visible` dönen her kaydı veritabanından ve ekranların kullandığı kurallarla yeniden sorar. Silinen, çöpe atılan veya yetkisi alınan kayıt, indeks geriden gelse de dönmez. Kontrol okunamazsa iş sonuçları hiç gösterilmez.

- `tenant.work.access` yoksa veya modül kapalıysa iş indeksleri sorgulanmaz. Talep için ayrıca gelen kutusu okuma izni gerekir.
- Metnin ilk 4000 karakteri aranır. Görev yorumları ve dosya ekleri indekslenmez. Atanan, statü, öncelik ve etiket adı yoktur; eklenirse onların değişikliği de izlenmelidir.
- Kanal sonucu kanalı açar, mesaja kaydırmaz.
- Kanal adı, departman adı veya müşteri adı değişince eski belgeler yeniden yazılmaz; `search-reindex` yeniler.
- Saklama ve imha, üyelikten ayrılma ve cascade silmeler olay yazmaz. `app:work:search-prune` her gece kaydı kalmayan belgeleri siler (`Indexer.Prune`); o zamana kadar son kontrol bunları gizler.
- Yeni indeksler boşsa uygulama açılışta doldurur.

## Yazmak

```go
err := access.Write(ctx, q, orgID, add, remove) // q: çağıranın transaction'ı
err := access.DeleteObject(ctx, q, orgID, project)
```

- `Write`, işlemi yapanın yetkisine **bakmaz**. Çağıran önce `CheckUntil` ile `can_manage` sorar.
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

Kişinin eriştikleri Redis'te organizasyonun yetki sürümüyle saklanır. Sürüm, yetkiyi etkileyen her değişiklikte aynı commit'te artar (`work_authz_versions`, migration 000250). Anahtarda ayrıca en son başlayan veya biten süreli yetkinin zamanı vardır; süre dolunca eski cevap kullanılmaz. Değişikliği API, SCIM veya onboarding yapmış olabilir; çağıranın temizlemesi gereken bir şey yoktur. Redis kapalıysa cevap veritabanından gelir.
