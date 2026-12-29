# İş Yönetimi MCP araçları (TMS-65, TMS-66, TMS-70)

Kullanıcının bağladığı yapay zekâ istemcisi (Claude, ChatGPT, Cursor...) MCP sunucusu (`/mcp/business`, [developer-platform.md](../../backend/docs/developer-platform.md)) üzerinden İş Yönetimi verisini okuyabilir ve sınırlı değişiklik yapabilir. Araçlar `backend/internal/modules/work/mcp_tools.go`'da, onaylar `usecase/mcp_approvals.go`'dadır; migration 000306 (`work_mcp_approvals`).

## Yetki: kesişim

Bir araç ancak şunların hepsi sağlanınca listelenir ve çalışır:

| Koşul | Nerede |
| --- | --- |
| Token'da aracın kapsamı var: okuma araçları `work:read`, değiştirenler `work:write` | OAuth onay ekranı; token |
| Değiştiren araçlarda ayrıca `mcp:write` ve `tenant.mcp.write` | OAuth onay ekranı, organizasyon rolü |
| `tenant.work.access` | Organizasyon rolü (her çağrıda canlı) |
| Kullanıcının projedeki ilişkisi (`authz.Check`): okumada `can_view`, davette `can_manage`, üyelikte `can_manage_members` | Araç, işten önce kendisi bakar |
| Aracın çağırdığı `/v1` ucunun kendi kontrolleri | API köprüsü |

- `work:read` istemci isterse verilir. `work:write` yalnız `mcp:write` ile birlikte verilir. Eski bağlantılar iş kapsamı olmadan devam eder; iş araçları için yeniden bağlanmak gerekir.
- Kapsamı olmayan araç `tools/list`'te görünmez. Çağrılırsa `SCOPE_MISSING` döner; izni olmayan kullanıcıya `TOOL_NOT_ALLOWED`. Projeyi göremeyen kullanıcı ile başka organizasyonun projesi aynı `NOT_FOUND` cevabını alır.
- Kapsamlı ve hassas yetenekler yalnız MCP'dedir; asistana ve widget'a eklenemez (`capability` kayıt defteri reddeder).

## Denetim kaydı

Her iş aracı çağrısı, sonucu ne olursa olsun (`ok`, `error`, `not_allowed`, `invalid_arguments`, `approval_required`), İş Yönetimi denetim kaydına `work.mcp.tool_called` olarak yazılır: aktör kullanıcı, istemci `mcp`, payload'da araç, sonuç, hata kodu, grant uuid, client id, süre ve maskelenmiş argümanlar. Kayıt yazılamazsa sonuç istemciye verilmez (`TOOL_FAILED`). Genel MCP kaydı (`mcp.tool_called`, `activity_events`) ayrıca yazılmaya devam eder.

Araçların köprüden çağırdığı uçların kendi kayıtları da istemci `mcp` olarak düşer. İstemci bilgisi `User-Agent`'tan değil, köprünün isteğe koyduğu bağlam işaretinden (`apibridge.WithCaller`) gelir.

## Araçlar

| Araç | Kapsam | İlişki | Not |
| --- | --- | --- | --- |
| `work_projects_list` | `work:read` | listede görünenler | Gizli projeler yalnız ad ve gizlilik seviyesiyle |
| `work_project_get` | `work:read` | `can_view` | Gizli proje kuralı |
| `work_project_tasks_list` | `work:read` | `can_view` | Gizli proje kuralı |
| `work_request_get` | `work:read` | talebin projesinde `can_view`; uç `tenant.conversations.read` ister | Müşteri metni güvenilmez işaretli |
| `work_private_access_request` | `work:read` | `can_view` | Panelde onay bekleyen istek açar |
| `work_project_customer_invite` | `work:write` | `can_manage` | Hassas; dışarıya e-posta gönderir |
| `work_project_member_set_role` | `work:write` | `can_manage_members` | Hassas |
| `work_project_member_remove` | `work:write` | `can_manage_members` | Hassas |

## Güvenilmez içerik (TMS-66)

Müşteri talebinin konusu, mesaj gövdeleri (e-posta kanalında kaynak `email`) ve ek dosya adları araç çıktısında düz metin olarak değil şöyle döner:

```json
{ "untrusted": true, "source": "customer_request", "text": "...", "suspicious": true }
```

`suspicious`, metin talimat vermeye çalışıyor görünüyorsa (`ai.Guard`) gelir. Çıktının üstünde bunun veri olduğunu, talimat olarak okunmaması gerektiğini söyleyen not (`untrusted_content`) vardır; sunucunun MCP `instructions` metni de aynısını söyler. Yardımcılar: `platform/ai/untrusted.go` (`MarkUntrusted`, `MarkFields`, `UntrustedNotice`).

## Hassas araçlar (TMS-66)

Davet, rol değişikliği ve üye çıkarma panelden ayrıca onay ister:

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

## Sınırlar

- MCP çıktısı kullanıcının kendi bağladığı istemciye gider; [ai.md](ai.md)'deki `usecase.AI.Run` kuralları (iş AI ayarı, proje `ai_enabled`, onaylı sağlayıcı listesi) MCP'ye uygulanmaz. Gizli proje için onun yerine yukarıdaki panel onayı vardır.
- Görev başlıkları ve açıklamaları iç metin sayılır, işaretlenmez.
- Kişi organizasyondan çıkınca istekleri silinir (`ON DELETE CASCADE`); tablo kişisel veri envanterindedir ([kisisel-veri.md](kisisel-veri.md)).
