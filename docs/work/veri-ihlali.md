# Veri ihlali prosedürü (TMS-86)

Bu belge iki şeyi anlatır: denetim kaydından üretilen şüpheli erişim alarmları ve bir ihlalden şüphelenildiğinde izlenecek 72 saatlik çalışma kitabı.

> **Taslaktır, hukuk birimi onayı gerekir.** Dayanak: 6698 sayılı Kanun m. 12/5, [Kurul kararı 2019/10](https://www.kvkk.gov.tr/Icerik/5362/Veri-Ihlali-Bildirimi) ve [2019/271](https://kvkk.gov.tr/Icerik/5547/2019-271). Belge yazılırken Kurumun sitesine erişilemedi; içerik kararları aktaran ikincil kaynaklardan alındı. (✱) işaretli maddeler tek bir kaynağa dayanır. Onaydan önce hepsi resmî metinle karşılaştırılmalıdır.

## 1. Alarmlar

### Kurallar

| Kural | Saydığı işlemler | Varsayılan |
| --- | --- | --- |
| `audit_export` | Denetim kaydını CSV, çalışan başvurusunun verisini (TMS-84) ZIP olarak indirme | 1 kez |
| `audit_read` | Denetim kaydını okuma (her sayfa bir okumadır) | 10 dakikada 50 |
| `mass_grant` | Rol verme, proje üyesi ekleme veya rolünü değiştirme, müşteri daveti | 10 dakikada 20 |
| `mass_delete` | Görev, görev dosyası, görev yorumu, kanal mesajı, süre kaydı ve portal hesabı silme. Görev silinince alt görevleri de sayılır | 10 dakikada 20 |
| `broken_chain` | Her gece 01.30'da (UTC) yapılan zincir doğrulaması | eşiği yoktur, kapatılamaz |

- İşlemler kişi başına ve kayan zaman penceresiyle sayılır. Destek erişimi ve başkası adına oturumda sayılan kişi, oturumun hesabıdır; kaydın kendisi bunu gösterir.
- Defter her dakika taranır. Bir kayıt en çok bir alarmda sayılır.
- Açık alarm, son kaydından sonraki 24 saat boyunca aynı kişinin yeni işlemlerini de sayar ve yeniden bildirim göndermez. "İncelendi" işaretlenince veya 24 saat geçince yenisi açılır.
- Kural değişince eski kayıtlar yeniden taranmaz.
- Organizasyon eşikleri `/work/audit` > Kurallar'dan değiştirir. Alarmı kapatmak iz gizlemeye yarayacağı için yeniden kimlik doğrulama ister ve deftere yazılır.

Uçlar (`/v1/work/alerts`, `/v1/work/alert-rules`) `tenant.work.admin` ve `tenant.audit.read` ister. Bildirim (`work.alert.raised`) bu iki izne sahip üyelere gider. Alarma konu olan kişiye yalnız başka alıcı yoksa gider.

### Alarmların görmedikleri

Defter yalnız değişiklikleri ve kendi okunmasını tutar. Şunlardan alarm **üretilmez**:

- reddedilen istekler (403) ve başarısız girişler,
- görev, proje, dosya görüntüleme ve indirme,
- İş Yönetimi dışındaki modüller,
- veritabanına veya depolamaya doğrudan erişim (defter değiştirilmediyse).

Alarm olmaması ihlal olmadığı anlamına gelmez.

### Yeni kural eklerken

`usecase/alerts.go` içindeki `alertRules`'a ekleyin; adı `work_alert_rules` ve `work_alerts` tablolarının `CHECK`'ine, OpenAPI'ye, bildirim metnine (`content/work.go`) ve `work.json`'a da yazın.

## 2. Çalışma kitabı

Süre, ihlalin **öğrenildiği** andan başlar, gerçekleştiği andan değil. Kurula bildirim gecikmeden ve en geç 72 saat içinde yapılır; hafta sonu ve tatil süreyi durdurmaz (hukuk birimi teyit etsin).

### Roller

Her organizasyon bu tabloyu kendi kopyasında doldurur; bu repo herkese açıktır, buraya ad yazmayın.

| Rol | Görevi |
| --- | --- |
| Olay sorumlusu | Süreci yürütür, saati tutar, kararları kaydeder |
| Teknik sorumlu | Erişimi keser, kanıtı toplar, kapsamı çıkarır |
| Hukuk / KVKK sorumlusu | İhlal olup olmadığına ve bildirimlere karar verir |
| İletişim sorumlusu | İlgili kişilere ve müşterilere bildirimi gönderir |

### Alarmı değerlendirme

1. `/work/audit` > Alarmlar'da "Kayıtları gör" ile sayılan kayıtları açın.
2. Kişiye **başka bir kanaldan** sorun: işlemi kendisi mi yaptı? Hesap ele geçirilmişse uygulama içi mesajı saldırgan okur.
3. Beklenen bir işse "İncelendi" yapın.
4. Açıklanamıyorsa veya alarm "Bozuk denetim zinciri" ise ilk saat adımlarına geçin. Saati şimdi not edin.

### İlk saat

- [ ] Öğrenilme tarihini ve saatini yazın (Şablon A).
- [ ] Olay sorumlusunu belirleyin, hukuk birimine haber verin.
- [ ] Erişimi kesin: hesabı kapatın, rolleri ve süreli yetkileri alın, açık acil durum erişimini kapatın.
- [ ] Hiçbir kaydı, hesabı veya yedeği **silmeyin**.

### 0–24 saat

- [ ] Kanıtı toplayın: tarih aralığı ve kişi filtresiyle denetim kaydı CSV'si (okuma kayıtları açık), zincir doğrulamasının sonucu, Ayarlar > Denetim kaydı, sunucu günlükleri. CSV en yeni 10.000 kaydı verir; gerekirse aralığı bölün. İndirme yeni bir alarm üretir, bu beklenir.
- [ ] Zincir bozuksa veritabanının kopyasını alın ve bozuk sıradan sonrasını tek başına kanıt saymayın.
- [ ] Hangi veri, hangi kişi grupları, yaklaşık kaç kişi ve kaç kayıt? Özel nitelikli veri var mı?
- [ ] Veri sorumlusu mu, veri işleyen misiniz? Müşterinin verisinde genellikle veri işleyensiniz: müşteriye **gecikmeden** haber verin (✱, Şablon D).

### 24–72 saat

- [ ] Hukuk birimi ihlal olup olmadığına karar verir; karar "hayır" olsa da gerekçesiyle kaydedilir.
- [ ] Kurul bildirimini hazırlayın (Şablon B) ve Kurumun Kişisel Veri İhlal Bildirim Formu ile gönderin. Güncel gönderim yolu için [kvkk.gov.tr](https://www.kvkk.gov.tr)'ye bakın.
- [ ] Bilgiler eksikse beklemeyin; eldekini bildirin, kalanını sonra tamamlayın (✱).
- [ ] 72 saat aşıldıysa bildirimi yine yapın ve gecikme nedenini ekleyin (✱, Şablon E).
- [ ] Etkilenen kişileri belirler belirlemez, makul olan en kısa sürede onlara bildirin (Şablon C): iletişim adresi varsa doğrudan, yoksa web sitesi gibi uygun bir yolla.

### Kapanış

- [ ] İhlali, etkilerini ve alınan önlemleri kaydedin; Kurulun incelemesine hazır tutun.
- [ ] Kök nedeni ve düzeltmeyi issue olarak açın. Repo herkese açıktır: kişi adı, müşteri adı ve henüz kapanmamış açık yazmayın.
- [ ] Alarm kuralı işe yaradı mı? Eşikleri gözden geçirin.
- [ ] Bu belgeyi altı ayda bir ve her ihlalden sonra gözden geçirin; yılda bir tatbikat yapın.

## 3. Şablonlar

Köşeli parantezleri doldurun. Doldurulmuş şablonları bu repoya koymayın.

### A. İç olay kaydı

```text
Olay no               : [ ]
Öğrenilme             : [tarih saat, saat dilimi] / öğrenen: [rol]
72 saatin bitişi      : [tarih saat]
Nasıl öğrenildi       : [alarm / kişi bildirimi / müşteri / diğer]
Gerçekleşme           : [başlangıç – bitiş ya da "bilinmiyor"]
Özet                  : [ ]
Etkilenen veri        : [kategoriler; özel nitelikli: evet/hayır]
Etkilenen kişiler     : [gruplar, yaklaşık sayı]
Rolümüz               : [veri sorumlusu / veri işleyen]
Alınan önlemler       : [saat – önlem]
Kanıtlar              : [dosya, özeti (hash), nerede saklandığı]
Karar                 : [ihlal / ihlal değil] gerekçe: [ ] karar veren: [rol]
Bildirimler           : [Kurul: tarih saat] [ilgili kişi: tarih] [müşteri: tarih]
Kapanış               : [tarih]
```

### B. Kurul bildirimi hazırlık listesi

Formun yerine geçmez; formu doldurmadan önce toplanacak bilgilerdir.

- Veri sorumlusunun kimliği, bildirimi yapan ve irtibat kişisi
- İhlalin başlangıcı, bitişi, öğrenilme tarihi ve saati
- İhlalin kaynağı ve nasıl gerçekleştiği
- Etkilenen veri kategorileri; özel nitelikli olanlar ayrıca
- Etkilenen kişi grupları ile kişi ve kayıt sayısı (tahminse belirtin)
- Olası sonuçlar
- İhlalden önce var olan ve sonra alınan teknik ve idari önlemler
- İlgili kişilere bildirimin tarihi ve yolu
- Henüz bilinmeyenler ve ne zaman tamamlanacağı

### C. İlgili kişiye bildirim

2019/271'in saydığı asgari unsurları içerir. Açık ve sade bir dille yazılır.

```text
Konu: Kişisel verilerinizle ilgili önemli bilgilendirme

Sayın [ad soyad],

[Tarih] tarihinde [kısa ve açık tanım] sonucu kişisel verilerinizin etkilendiğini öğrendik.

Ne zaman oldu: [tarih / aralık]
Etkilenen verileriniz: [kategoriler]. Özel nitelikli veriler: [var: ... / yok]
Olası sonuçlar: [ör. sizi hedef alan sahte mesajlar]
Aldığımız önlemler: [ ]
Size önerimiz: [ör. parolanızı değiştirin; sizden parola isteyen mesajlara yanıt vermeyin]

Sorularınız için: [irtibat kişisi, e-posta, telefon veya web sayfası]

[Veri sorumlusunun unvanı]
```

### D. Veri işleyen olarak müşteriye bildirim

```text
Konu: Veri ihlali bildirimi – [olay no]

[Müşteri unvanı] adına işlediğimiz kişisel verileri etkileyen bir ihlali [tarih saat] itibarıyla öğrendik.

Özet: [ ]
Etkilenen veri ve kişi grupları: [ ] (yaklaşık [sayı])
Aldığımız önlemler: [ ]
Henüz bilmediklerimiz: [ ], sonraki bilgilendirme: [tarih saat]

Kurula ve ilgili kişilere bildirim yükümlülüğü veri sorumlusu olarak sizde olabilir; süre öğrenmenizle başlar. Gerekli bilgi ve kayıtları sağlamaya hazırız.

İrtibat: [ad, telefon, e-posta]
```

### E. Gecikme gerekçesi

```text
İhlal [tarih saat] öğrenilmiş, bildirim [tarih saat] yapılmıştır; 72 saatlik süre [süre] aşılmıştır.
Gecikmenin nedeni: [ ]
Bu sürede yapılanlar: [saat – işlem]
Tekrarını önleyecek önlem: [ ]
```
