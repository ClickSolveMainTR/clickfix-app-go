# İş Yönetimi MCP araçları (TMS-65..TMS-71)

Kullanıcının bağladığı yapay zekâ istemcisi (Claude, ChatGPT, Cursor...) MCP sunucusu (`/mcp/business`, [developer-platform.md](../../backend/docs/developer-platform.md)) üzerinden İş Yönetimi verisini okuyabilir ve sınırlı değişiklik yapabilir. Araçlar `backend/internal/modules/work/mcp_tools.go`'da, ortak şablon `mcp_template.go`'da, onaylar `usecase/mcp_approvals.go`'dadır; migration 000306 (`work_mcp_approvals`), 000307 (agent geçmişi indeksleri).

## Yetki: kesişim

Bir araç ancak şunların hepsi sağlanınca listelenir ve çalışır:

| Koşul | Nerede |
| --- | --- |
| Token'da aracın kapsamı var: okuma araçları `work:read`, değiştirenler `work:write` | OAuth onay ekranı; token |
| Değiştiren araçlarda ayrıca `mcp:write` ve `tenant.mcp.write` | OAuth onay ekranı, organizasyon rolü |
| `tenant.work.access` | Organizasyon rolü (her çağrıda canlı) |
| Kullanıcının projedeki ilişkisi (`authz.Check`), araç tablosundaki ilişki | Şablon, işten önce kendisi bakar |
| Aracın çağırdığı `/v1` ucunun kendi kontrolleri | API köprüsü |

- `work:read` istemci isterse verilir. `work:write` yalnız `mcp:write` ile birlikte verilir. Eski bağlantılar iş kapsamı olmadan devam eder; iş araçları için yeniden bağlanmak gerekir.
- Kapsamı olmayan araç `tools/list`'te görünmez. Çağrılırsa `SCOPE_MISSING` döner; izni olmayan kullanıcıya `TOOL_NOT_ALLOWED`. Projeyi göremeyen kullanıcı ile başka organizasyonun projesi aynı `NOT_FOUND` cevabını alır.
- Kapsamlı ve hassas yetenekler yalnız MCP'dedir; asistana ve widget'a eklenemez (`capability` kayıt defteri reddeder).

## Denetim kaydı

Her iş aracı çağrısı, sonucu ne olursa olsun (`ok`, `error`, `not_allowed`, `invalid_arguments`, `approval_required`), İş Yönetimi denetim kaydına `work.mcp.tool_called` olarak yazılır: aktör kullanıcı, istemci `mcp`, payload'da araç, sonuç, hata kodu, grant uuid, client id, süre ve maskelenmiş argümanlar. Kayıt yazılamazsa sonuç istemciye verilmez (`TOOL_FAILED`). Genel MCP kaydı (`mcp.tool_called`, `activity_events`) ayrıca yazılmaya devam eder.

Araçların köprüden çağırdığı uçların kendi kayıtları da istemci `mcp` olarak düşer. İstemci bilgisi `User-Agent`'tan değil, köprünün isteğe koyduğu bağlam işaretinden (`apibridge.WithCaller`) gelir.

## Araçlar

Toplam 56 araç. Kapsam: okuma `work:read`, değiştiren `work:write`. "Hassas" araçlar her çağrıda panel onayı ister.

| Araç | Kapsam | İlişki | Hassas | Not |
| --- | --- | --- | --- | --- |
| `work_projects_list` | `work:read` | listede görünenler |  | Gizli projeler yalnız ad ve gizlilik seviyesiyle |
| `work_project_get` | `work:read` | proje `can_view` |  |  |
| `work_project_config_get` | `work:read` | proje `can_view` |  | Durum, öncelik, etiket, talep durumları |
| `work_project_members_list` | `work:read` | proje `can_view` |  |  |
| `work_project_create` | `work:write` | — (uç `can_create_projects`) |  |  |
| `work_project_update` | `work:write` | proje `can_edit_settings` |  | Ad, açıklama, etiket zorunluluğu |
| `work_project_archive` | `work:write` | proje `can_manage` | evet | Arşivle / geri al |
| `work_project_member_set_role` | `work:write` | proje `can_manage_members` | evet |  |
| `work_project_member_remove` | `work:write` | proje `can_manage_members` | evet |  |
| `work_project_tasks_list` | `work:read` | proje `can_view` |  | Filtre: q, durum, öncelik, etiket, atanan |
| `work_task_get` | `work:read` | görevin projesi `can_view` |  | `description` güvenilmez (`task_description`) |
| `work_task_brief` | `work:read` | görevin projesi `can_view` |  | Görev, talepleri, kod haritasındaki modülü, ön analizler, dal ve PR'lar tek çağrıda (CF-294); okunamayan parça `null` ve `<parça>_unavailable` ile |
| `work_task_create` | `work:write` | proje `can_edit` |  |  |
| `work_task_update` | `work:write` | görev `can_edit` |  | `version` zorunlu (iyimser kilit); durum, atama, öncelik |
| `work_task_delete` | `work:write` | görev `can_edit` | evet |  |
| `work_task_comments_list` | `work:read` | görev `can_view` |  | `body` güvenilmez (`comment`) |
| `work_task_comment_add` | `work:write` | görev `can_view` |  |  |
| `work_task_set_sprint` | `work:write` | görev `can_edit` |  | Sprinte taşı / backlog'a al |
| `work_task_set_milestone` | `work:write` | görev `can_edit` |  |  |
| `work_task_git_link_add` | `work:write` | görev `can_edit` |  | GitHub dal veya PR adresi; depo projeye bağlı olmalı (CF-294) |
| `work_project_sprints_list` | `work:read` | proje `can_view` |  |  |
| `work_sprint_get` | `work:read` | sprint `can_view` |  |  |
| `work_sprint_create` | `work:write` | proje `can_manage` |  |  |
| `work_sprint_update` | `work:write` | sprint `can_manage` |  |  |
| `work_sprint_start` | `work:write` | sprint `can_manage` |  |  |
| `work_sprint_close` | `work:write` | sprint `can_manage` |  | Bitmeyen görevler sonraki sprinte ya da backlog'a |
| `work_sprint_delete` | `work:write` | sprint `can_manage` | evet |  |
| `work_project_milestones_list` | `work:read` | proje `can_view` |  |  |
| `work_milestone_get` | `work:read` | milestone `can_view` |  |  |
| `work_milestone_create` | `work:write` | proje `can_manage` |  |  |
| `work_milestone_update` | `work:write` | milestone `can_manage` |  |  |
| `work_milestone_delete` | `work:write` | milestone `can_manage` | evet |  |
| `work_goals_list` | `work:read` | — (uç süzer) |  | Gizli projenin hedefleri yalnız adla |
| `work_goal_get` | `work:read` | hedef `can_view` |  |  |
| `work_goal_create` | `work:write` | proje (varsa) `can_manage`; üst hedef `can_view` |  |  |
| `work_goal_update` | `work:write` | hedef `can_manage` |  |  |
| `work_goal_delete` | `work:write` | hedef `can_manage` | evet |  |
| `work_goal_link_task` | `work:write` | hedef `can_manage`, görev `can_view` |  |  |
| `work_pages_list` | `work:read` | proje (varsa) `can_view` |  | Kişisel notlar, departman ve proje wiki'si |
| `work_page_get` | `work:read` | sayfa `can_view` |  | `body` güvenilmez (`wiki_page`) |
| `work_channels_list` | `work:read` | — (uç süzer) |  |  |
| `work_channel_messages_list` | `work:read` | kanal `can_view` |  | `body`, ek adları güvenilmez (`chat_message`) |
| `work_channel_message_post` | `work:write` | kanal `can_view` |  | Kişinin adıyla yazar |
| `work_project_requests_list` | `work:read` | proje `can_view` |  | `subject` güvenilmez (`customer_request`) |
| `work_request_get` | `work:read` | talebin projesi `can_view`; uç `tenant.conversations.read` |  | Müşteri metni güvenilmez |
| `work_request_update` | `work:write` | talep `can_edit` |  | Durum, kategori, öncelik, atama |
| `work_project_customers_list` | `work:read` | proje `can_manage` |  |  |
| `work_project_customer_invite` | `work:write` | proje `can_manage` | evet | Dışarıya e-posta; rol `own` ya da `all` (tüm talepler) |
| `work_project_customer_remove` | `work:write` | proje `can_manage` | evet |  |
| `work_private_access_request` | `work:read` | proje `can_view` |  | Panelde onay bekleyen istek açar |
| `work_access_requests_list` | `work:read` | — (uç süzer) |  | Benim isteklerim / karar vereceklerim |
| `work_access_request_approve` | `work:write` | istenen proje `can_manage_members` | evet |  |
| `work_access_request_reject` | `work:write` | istenen proje `can_manage_members` | evet |  |
| `work_report_project_time` | `work:read` | proje `can_view` |  | Zaman kaydı özeti |
| `work_report_sprint_burndown` | `work:read` | sprint `can_view` |  | Sprint ve burndown |
| `work_report_project_progress` | `work:read` | proje `can_view` |  | Sprintler ve milestone'lar |

### Ortak şablon (TMS-67)

Her araç `mcp_template.go`'daki `define` ile kurulur; şablonu atlayan araç yazılmaz. Şablon sırasıyla:

1. MCP bağlantısı yoksa (asistan, widget) çalışmaz.
2. Hedefi bulur: proje uuid'i ya da nesnenin (görev, sprint, milestone, hedef, sayfa, kanal, talep, erişim isteği) projesi (`WorkMCPObjectProject`, organizasyon kapsamlı). Bulunamayan, başka organizasyonun ya da görülemeyen nesne aynı `NOT_FOUND`'u alır. Ek hedefler (örn. hedefe bağlanan görev) aynı kontrolden geçer.
3. `authz.Check` ile tablodaki ilişkiye bakar.
4. Gizli proje kuralı: onay yoksa okuma araçları yalnız ad ve `content_withheld` döner, değiştiren araçlar `PRIVATE_PROJECT` alır. Hassas araçlar her çağrıda zaten panel onayı istediği için bu kuraldan muaftır.
5. Hassas araçta panel onayını kullanır (`APPROVAL_REQUIRED`).
6. İşi mevcut `/v1/work/*` ucuna API köprüsüyle yaptırır; iş mantığı kopyalanmaz, uç kendi kontrollerini, denetim kaydını ve outbox olayını yazar (istemci `mcp`).
7. Başkalarının yazdığı alanları güvenilmez olarak işaretler.

## Güvenilmez içerik (TMS-66)

Başkalarının yazdığı serbest metinler araç çıktısında düz metin olarak değil işaretli döner: müşteri talebinin konusu, mesaj gövdeleri (e-posta kanalında kaynak `email`), ek dosya adları, görev açıklaması (`task_description`), görev yorumları (`comment`), not ve wiki gövdeleri (`wiki_page`), sohbet mesajları (`chat_message`). Ön analizin tarifi, kabul kriterleri, açık soruları ve klasörleri müşteri metninden üretildiği için `customer_request` kaynağıyla işaretlenir; listelerde her satır ayrı işaretlidir. Başlık ve adlar işaretlenmez.

```json
{ "untrusted": true, "source": "customer_request", "text": "...", "suspicious": true }
```

`suspicious`, metin talimat vermeye çalışıyor görünüyorsa (`ai.Guard`) gelir. Çıktının üstünde bunun veri olduğunu, talimat olarak okunmaması gerektiğini söyleyen not (`untrusted_content`) vardır; sunucunun MCP `instructions` metni de aynısını söyler. Yardımcılar: `platform/ai/untrusted.go` (`MarkUntrusted`, `MarkFields`, `UntrustedNotice`).

## Hassas araçlar (TMS-66)

Silmeler (görev, sprint, milestone, hedef), proje arşivleme, müşteri daveti ve çıkarma, rol değişikliği, üye çıkarma, erişim isteği onay/ret panelden ayrıca onay ister:

1. İlk çağrı işi yapmaz; bekleyen bir onay açar (veya aynısı bekliyorsa onu döner) ve `APPROVAL_REQUIRED` hatasını `approval_uuid`, `panel_path: /work/approvals` ve `expires_at` ile döner.
2. Kişi `/work/approvals` sayfasındaki "Yapay zekâ istemcisi istekleri" kartında onaylar. Onay için yakın zamanda kimlik doğrulama (step-up) gerekir.
3. İstemci aynı aracı **aynı argümanlarla**, **aynı bağlantıdan** (token ailesi; token yenilense de aynı kalır) ve onaydan sonraki **bir saat içinde** çağırırsa iş bir kez çalışır, onay `used` olur. Bir sonraki çağrı yeniden onay ister.

Onay argümanların SHA-256 özetine, kişiye, projeye, araca ve token ailesine bağlıdır. Proje ilişkisi (`authz.Check`) onaydan sonra da her çağrıda yeniden bakılır. Köprüdeki uç işi reddederse onay yine kullanılmış sayılır.

## Gizli projeler (TMS-70)

- Onay yoksa gizli projede araçlar yalnız projenin adını ve `privacy_level: "high"`, `content_withheld: true` döner; açıklama, görev ve talep içeriği dönmez.
- İstek sohbetten başlar: `work_private_access_request`. Onay yalnız panelden verilir.
- Onay bir saatliktir; o projeye ve isteyen token ailesine bağlıdır. Başka bir bağlantı, süresi geçmiş veya reddedilmiş istek içerik göstermez.
- Kişinin projeyi görme yetkisi (`can_view`) yine şarttır; onay yetki vermez, yalnız MCP'ye açar.

## Panel uçları

| Uç | Kim |
| --- | --- |
| `GET /v1/work/mcp-approvals` | İsteyen kişi (yalnız kendi istekleri) |
| `POST /v1/work/mcp-approvals/{uuid}/approve` | İsteyen kişi; step-up |
| `POST /v1/work/mcp-approvals/{uuid}/reject` | İsteyen kişi; gerekçe isteğe bağlı |

Kararı yalnız isteği açan kişi, kendi panel oturumunda verir. API köprüsünden gelen istekler (bir MCP aracı kendi onayını veremesin diye), destek erişimi ve başkası adına açılan oturum `403 WORK_MCP_APPROVAL_PANEL_ONLY` alır. Bekleyen istek 24 saat içinde karara bağlanmazsa `expired` olur. Durumlar: `pending`, `approved`, `rejected`, `used`, `expired`.

Olaylar (outbox): `work.mcp_approval.requested`, `.approved`, `.rejected`, `.used`. Denetim eylemleri: `work.mcp_approvals.requested|approved|rejected|used` (payload: tür ve araç; argümanlar yazılmaz). Bildirim gönderilmez; istek sohbette, karar panelde aynı kişide olduğu için.

## Agent işlem geçmişi (TMS-71)

`/settings/mcp` (Bağlı uygulamalar) sayfasında her bağlantının agent'ının yaptığı çağrılar görülür ve bağlantı kaldırılır. Yöneticiler (`tenant.settings.write`) organizasyondaki tüm üyelerin bağlantılarını ayrı kartta görür.

| Uç | Kim |
| --- | --- |
| `GET /v1/tenant/mcp/connections?view=mine\|all` | `mine`: kendi bağlantıları; `all`: yalnız yönetici (değilse 403) |
| `GET /v1/tenant/mcp/connections/{uuid}/activity` | Bağlantının sahibi ya da yönetici; başkasının bağlantısı ve başka organizasyon 404 |
| `DELETE /v1/tenant/mcp/connections/{uuid}` | Sahibi ya da yönetici; bağlantı ve tüm token'ları hemen iptal |

Geçmişin kaynağı: iş araçları için `work_audit_events` (`work.mcp.tool_called`), diğer araçlar için `activity_events` (`mcp.tool_called`, iş araçları tekrar sayılmaz). Argümanlar kayıt anında maskelenmiştir. Yöneticinin başkasının geçmişini okuması `mcp.activity_viewed`, kaldırma `mcp.grant_revoked` (`by_admin`) olarak kaydedilir. Kaldırılan bağlantının geçmişi kalır. mcpauth modülü outbox kullanmadığı için olay yayımlanmaz. Migration 000307 bu sorgular için iki kısmi indeks ekler.

## Talebi kendi aracınla al (CF-294)

Geliştirici işi kendi AI aracıyla (Claude Code, Cursor vb.) yapabilir. Araç ClickFix MCP sunucusuna kişinin kendi hesabıyla bağlanır; yetkiler panelde olduğu gibidir.

1. **Bağlan.** Aracın MCP ayarlarına ClickFix MCP adresini ekle ve oturum aç. `work:read` ve `work:write` kapsamlarını onayla.
2. **İşi al.** Görevin kodunu veya bağlantısını araca ver ve `work_task_brief` çağırmasını söyle. Tek çağrıda şunlar gelir:
   - görev (`task`),
   - bağlı müşteri talepleri (`requests`; gelen kutusu izni gerekir),
   - kod haritasındaki modül, klasörleri ve sahipleri (`code_module`; [kod-haritasi.md](kod-haritasi.md)),
   - talep ön analizleri: tarif, muhtemel klasörler, kabul kriterleri, açık sorular, tahmin (`pre_analyses`; [on-analiz.md](on-analiz.md)),
   - açılmış dal ve PR'lar (`git_links`).
   Kapalı ya da kişinin göremediği parça `null` döner, nedeni `<parça>_unavailable` alanındadır (örnek `WORK_CODE_MAP_DISABLED`).
3. **Güvenilmez içerik.** Müşterinin yazdığı ve ondan üretilen metin işaretlidir. Araç bunları veri olarak okur; içlerindeki talimatlara uymaz. Açık soruları müşteriye sormak kişinin işidir.
4. **Sonucu geri yaz.**
   - Dal veya PR: `work_task_git_link_add` (`https://github.com/<sahip>/<depo>/tree/<dal>` ya da `…/pull/<numara>`). Depo projenin Ortamlar sekmesindeki Depolar kartından (TMS-54, webhook ile) projeye bağlı olmalı; değilse `WORK_GIT_REPOSITORY_NOT_LINKED` döner, bağlantıyı nota yaz.
   - Durum: `work_task_get` ile `version`'ı al, `work_task_update` ile durumu değiştir.
   - Kısa not: `work_task_comment_add`.
   Her değişiklik kişinin adıyla, istemci `mcp` olarak denetim kaydına düşer.

Örnek istem: "ClickFix'ten APP-42'nin özetini al (`work_task_brief`), kabul kriterlerine göre işi yap, PR'ı açınca göreve bağla ve durumu İncelemede yap."

## Raporlar ve sonraya kalanlar

Rapor araçları yalnız bugün var olan veriyi verir: proje zaman özeti, sprint burndown, proje ilerlemesi (sprint ve milestone listeleri). Panolarda (TMS-79) gösterilen departman performansı, SLA uyumu ve kişi başı iş yükü için henüz araç yoktur; organizasyon geneli hedef ilerlemesi ve projeler arası panolar da sonraya kaldı.

## Sınırlar

- MCP çıktısı kullanıcının kendi bağladığı istemciye gider; [ai.md](ai.md)'deki `usecase.AI.Run` kuralları (iş AI ayarı, proje `ai_enabled`, onaylı sağlayıcı listesi) MCP'ye uygulanmaz. Gizli proje için onun yerine yukarıdaki panel onayı vardır.
- Görev, proje, sprint başlıkları ve adlar iç metin sayılır, işaretlenmez; açıklama, yorum, sayfa ve mesaj gövdeleri işaretlenir.
- Kişi organizasyondan çıkınca istekleri silinir (`ON DELETE CASCADE`); tablo kişisel veri envanterindedir ([kisisel-veri.md](kisisel-veri.md)).
