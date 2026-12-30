# Raporlar ve panolar (TMS-78, TMS-79)

Departman ve proje özetleri (TMS-78) ve onları gösteren pano: `/work/dashboard` (TMS-79).

## Veri

`work_report_daily` her proje, gün (UTC) ve statü kategorisi için bir satır tutar: görev sayısı, puan ve süre (saniye). Worker saatte bir (`app:work:report-refresh`, her saatin 55. dakikası) arşivlenmemiş projelerin bugünkü satırlarını yeniden yazar. Geçmiş günler değişmez; günün son çalışması o günün değeri olarak kalır.

- Silinmiş görevler sayılmaz. Alt görevler ayrı görev sayılır.
- Süre, görevlerin bitmiş zaman kayıtlarıdır; çalışan zamanlayıcı sayılmaz.
- Süre kaydın yapıldığı güne göre değil, görevin o andaki kategorisine göre toplanır.
- Tabloda kişisel veri yoktur. Departman tutulmaz; okunurken projenin sahip departmanı geçerlidir.

## Uçlar

| Uç | Kim |
| --- | --- |
| `GET /v1/work/projects/{uuid}/report` | Projeyi gören |
| `GET /v1/work/departments/{uuid}/report` | İş Yönetimi'ne erişen herkes; toplam yalnız gördüğü projelerden |

- Departman özeti departmanın **sahibi olduğu** projeleri toplar. Katkı verdiği projeler ve arşivlenmiş projeler girmez.
- Kullanıcının görmediği gizli proje sayılmaz. Bu yüzden aynı departman için iki kişi farklı toplam görebilir.
- Puan ve süre birbirine çevrilmez. `points` yalnız hikâye puanı ölçen projelerden, `seconds` yalnız zaman takibi yapan projelerden gelir; hiçbiri ölçmüyorsa `null`'dır. Ölçü projenin, yoksa sahip departmanın ayarıdır.
- Rakamlar en çok yaklaşık bir saat geridedir. `refreshed_at` sayılan en eski satırın zamanıdır; ilk tazelemeden önce `null`'dır ve sayılar sıfırdır. Yeni açılan proje ilk tazelemeye kadar sıfır görünür.
- Arşivlenen projenin özeti arşivlenmeden önceki son halidir.

## Panolar (TMS-79)

`/work/dashboard` bir departman ya da proje için özet, görev trendi, SLA uyumu, iş yükü, hedef ilerlemesi ve proje görünümünde sprint burndown gösterir. Departman görünümünde projeler yan yana listelenir.

| Uç | Kim |
| --- | --- |
| `GET /v1/work/projects/{uuid}/dashboard?days=7\|30\|90` | Projeyi gören |
| `GET /v1/work/departments/{uuid}/dashboard?days=…` | İş Yönetimi'ne erişen herkes; yalnız gördüğü projelerden |

`days` bugünü ve önceki günleri sayar, varsayılan 30'dur; başka değer `400`'dür.

- **Trend:** günlük özet satırlarından gün sonundaki açık (`todo`, `in_progress`, `in_review`) ve tamamlanmış görevler. Worker'ın çalışmadığı gün listede yoktur.
- **SLA uyumu:** projeye bağlı taleplerin ilk yanıt ve çözüm süreleri. Süre, ihlal edildiği ya da tamamlandığı anda sayılır; ihlal edilmişse geç tamamlansa da ihlaldir. Devam eden süre ve silinmiş talep sayılmaz. Sonraki yanıt süresi yalnız son turu sakladığı için sayılmaz. Yüzde aşağı yuvarlanır; sonuçlanan süre yoksa `null`'dır.
- **İş yükü:** bitmemiş (`done` ve `cancelled` dışındaki) görevler, atanan kişiye göre; gecikmiş, bitiş tarihi bugünden önce olandır. Projeyi ya da departmanı **yöneten** (`can_manage`) herkesi görür (`workload_scope: all`), diğerleri yalnız kendi satırını (`own`). Süzme sunucudadır.
- Hedefler ve burndown kendi uçlarından okunur (TMS-34, TMS-32).

## Dışa aktarma (TMS-80)

Görev listesi, proje listesi, proje talepleri ve pano CSV ya da Excel (`xlsx`) olarak indirilir. Ayrı bir izin yoktur: dosyada yalnız kullanıcının ekranda gördüğü kayıtlar bulunur, çünkü satırlar ekranın kullandığı usecase'lerden gelir.

| Uç | İçerik |
| --- | --- |
| `GET /v1/work/projects/export` | Proje listesi, listenin filtreleriyle |
| `GET /v1/work/projects/{uuid}/tasks/export` | Görev listesi, filtre ve sıralamasıyla |
| `GET /v1/work/projects/{uuid}/requests/export` | Gelen kutusunda da görülen talepler (`tenant.conversations.read` gerekir) |
| `GET /v1/work/{projects,departments}/{uuid}/dashboard/export?section=…` | `summary`, `trend`, `sla` ya da `workload`; dosya tek tablodur |

- `format` (`csv`, `xlsx`) zorunludur; `locale` (`tr`, `en`) başlıkların dilidir.
- Liste dosyası en çok 10.000 satırdır; aşılırsa arayüz uyarır.
- CSV'de formül gibi başlayan metinlerin önüne `'` konur.
- Her aktarma denetim kaydına yazılır ([denetim.md](denetim.md)); kayıt yazılamazsa dosya verilmez.
- Hedefler ve burndown dışa aktarılmaz.
