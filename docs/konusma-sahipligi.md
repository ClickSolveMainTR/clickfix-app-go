# Konuşma sahipliği

Bir konuşmaya kimin cevap verdiği `conversations.owner_type` alanında tutulur: `none` (henüz kimse), `human`, `ai`. Geçiş kuralları tek yerdedir: `backend/internal/modules/aiagents/ownership` (`Next`). Yazma `conversations/repository/owner.go` içindeki `Own` ile, konuşma kilidi altında ve ilgili işlemle aynı veritabanı işleminde olur. Her değişiklik zaman çizelgesine (`owner_changed`) ve denetim kaydına (`conversations.owner_changed`) yazılır.

| Olay | Sonuç |
|---|---|
| AI cevabı gönderilir | `none` → `ai` |
| Temsilci müşteriye yazar (panel, API ya da kanalın kendi uygulaması) | `human` |
| Kullanıcıya atama | `human` |
| Atama kaldırılır | Konuşmada hiç insan mesajı yoksa `none`, varsa `human` kalır |
| Takıma atama, devir bildirimi, kapanma, yeniden açılma | Değişmez |
| Birleştirme, bölme | Taşınan mesajların sahibi yeni konuşmaya geçer |

## Gölge mod

AI'ın susma kararı hâlâ eski kuraldan gelir: atanmış kullanıcı ya da herhangi bir zamanda yazılmış insan mesajı. Her cevap işinde iki karar karşılaştırılır; farklıysa `ai_owner_mismatch` uyarısı loglanır. `recorded=false` olan satırlar geri doldurulmamış konuşmalardır. Log konuşma uuid'sini taşır, mesaj metnini taşımaz.

## Geri doldurma

Komut organizasyon organizasyon çalışır, varsayılanı yalnız sayımdır. Canlıda çalıştırmak ayrı onay ister; önce test organizasyonu.

```bash
/app/backfill-conversation-owners -org <organizasyon uuid>
```

```bash
/app/backfill-conversation-owners -org <organizasyon uuid> -apply
```

Yalnız `owner_changed_at` boş olan satırları yazar, yarıda kesilip yeniden çalıştırılabilir. Cevapsız konuşmalar `none` ve tarihsiz kalır. Yazılan satırların `updated_at` değeri de değişir.
