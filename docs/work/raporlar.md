# Raporlar (TMS-78)

Departman ve proje özetleri. Panolar (TMS-79) bu veriyi okur.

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
