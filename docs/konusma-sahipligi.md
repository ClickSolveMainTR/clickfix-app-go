# Konuşma sahipliği

Bir konuşmaya kimin cevap verdiği `conversations.owner_type` alanında tutulur: `none` (henüz kimse), `human`, `ai`. Geçiş kuralları tek yerdedir: `backend/internal/modules/aiagents/ownership` (`Next`). Yazma `conversations/repository/owner.go` içindeki `Own` ile, konuşma kilidi altında ve ilgili işlemle aynı veritabanı işleminde olur. Her değişiklik zaman çizelgesine (`owner_changed`) ve denetim kaydına (`conversations.owner_changed`) yazılır.

| Olay | Sonuç |
|---|---|
| AI cevabı gönderilir | `none` → `ai` |
| Temsilci müşteriye yazar (panel, API ya da kanalın kendi uygulaması) | `human` |
| Kullanıcıya atama | `human` |
| Atama kaldırılır | Konuşmada hiç insan mesajı yoksa `none`, varsa `human` kalır |
| Takıma atama, devir bildirimi, kapanma, yeniden açılma | Değişmez |
| "AI'a ver" (MCF-15) | `ai`, kullanıcı ataması kalkar, takım kalır |
| Birleştirme, bölme | Taşınan mesajların sahibi yeni konuşmaya geçer |

## Gölge mod

`owner_rule` kapalıyken (varsayılan) AI'ın susma kararı eski kuraldan gelir: atanmış kullanıcı ya da herhangi bir zamanda yazılmış insan mesajı. Her cevap işinde iki karar karşılaştırılır; farklıysa `ai_owner_mismatch` uyarısı loglanır. `recorded=false` olan satırlar geri doldurulmamış konuşmalardır. Log konuşma uuid'sini taşır, mesaj metnini taşımaz.

## Geri doldurma

Komut organizasyon organizasyon çalışır, varsayılanı yalnız sayımdır. Canlıda çalıştırmak ayrı onay ister; önce test organizasyonu.

```bash
/app/backfill-conversation-owners -org <organizasyon uuid>
```

```bash
/app/backfill-conversation-owners -org <organizasyon uuid> -apply
```

Yalnız `owner_changed_at` boş olan satırları yazar, yarıda kesilip yeniden çalıştırılabilir. Cevapsız konuşmalar `none` ve tarihsiz kalır. Yazılan satırların `updated_at` değeri de değişir.

## Sahiplik kuralı ve "AI'a ver" (MCF-15)

`ai_agent_configs.owner_rule` organizasyon bazlıdır, varsayılanı kapalıdır ve panelden ya da API'den değişmez. Açıkken AI yalnız `owner_type = 'human'` olan konuşmada susar; sahibi kaydedilmemiş (tarihsiz) konuşmada eski kural sürer. Karar tek yerdedir: `ownership.PersonAnswers`.

Açma sırası (canlıda her adım ayrı onay ister): geri doldurma, loglarda `ai_owner_mismatch` kalmadığını görme, bayrağı açma. Sahibi eksik cevaplı konuşma varsa komut açmayı reddeder. Kapatmak eski davranışa döner; `off` geri alma yoludur.

```bash
/app/backfill-conversation-owners -org <organizasyon uuid> -owner-rule on
```

```bash
/app/backfill-conversation-owners -org <organizasyon uuid> -owner-rule off
```

`POST /v1/tenant/conversations/{uuid}/hand-to-ai` (izin: `tenant.conversations.hand_to_ai`) konuşmayı AI'a verir. Müşterinin cevaplanmamış son mesajı varsa `conversations.handed_to_ai` olayı yazılır ve AI o mesajı hemen cevaplar. `ai_agent_jobs` mesaj başına tek iş tuttuğu için eski cevap işi `ai_agent_job_archive` tablosuna taşınır. AI'a verilmiş konuşmayı yönlendirme temsilciye atamaz; AI yeniden ekibe devrederse atama normal işler.
