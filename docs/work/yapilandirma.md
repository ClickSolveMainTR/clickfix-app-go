# Görev ayarları: statüler, etiketler, öncelikler, talep listeleri

Bir projedeki görevlerin hangi statüleri, etiketleri ve öncelikleri kullanacağı burada belirlenir (TMS-21). Kod: `usecase/config.go`, tablolar: `work_config_sets` ve `work_config_items` (migration 000258). Taleplerin statüleri ve kategorileri de aynı yapıdadır (TMS-46, [talepler.md](talepler.md)); aşağıda "talep" denmeyen kurallar görevler içindir.

## Miras

Her tür (`status`, `label`, `priority`, `request_status`, `request_category`) sıralı bir listedir. Proje için geçerli liste ilk bulunandır:

1. projenin kendi listesi
2. sahip departmanın listesi
3. şirket varsayılanı

- Liste bütün olarak miras alınır, madde madde birleştirilmez.
- Özelleştirmek kopya almaktır. Kendi listesi olan proje, departmanda veya şirkette sonradan yapılan değişiklikten etkilenmez.
- Boş etiket listesi de bir tercihtir; miras alınıyor anlamına gelmez.
- Katkı veren departmanların listesi projeye geçmez.
- Her şirkette bütün listeler hep vardır: yeni şirkete veritabanı ekler (`work_seed_config`). Şirket listesi silinmez.

## Kurallar

- Statünün adı serbest, kategorisi sabittir: `todo`, `in_progress`, `in_review`, `done`, `cancelled`. Rapor, pano ve otomasyon ada değil **kategoriye** bakar.
- Statü listesinde en az bir `todo` ve bir `done` bulunur. Bir kategorinin varsayılanı, listedeki ilk statüsüdür.
- Talep statülerinin kategorileri `open`, `pending` ve `resolved`'dır; listede her birinden en az bir tane bulunur.
- Öncelikler en acilden en az acile sıralanır. Tam olarak bir tanesi `is_default`'tur ve yeni göreve verilir.
- Ad, listede bir kez geçer. Bir listede en fazla 100 madde olur.

## Uçlar

| Uç | Kim |
| --- | --- |
| `GET /v1/work/projects/{uuid}/config` | Projeyi görebilen |
| `PUT`, `DELETE /v1/work/projects/{uuid}/config/{kind}` | Projede `can_manage` |
| `GET /v1/work/scopes/{organization\|department}/{uuid}/config` | İş Yönetimi kullanıcısı |
| `PUT`, `DELETE /v1/work/scopes/{organization\|department}/{uuid}/config/{kind}` | Kapsamda `can_manage` veya `tenant.work.admin` |

`PUT` listenin tamamını sırasıyla alır: `uuid`'li madde korunur, `uuid`'siz madde eklenir, gönderilmeyen silinir. `version` okunan sürümdür, miras alınan listede `0`'dır; araya başka kayıt girdiyse `409 WORK_CONFIG_CHANGED` döner. `DELETE` mirasa döndürür.

Değişiklik `work.config.updated` olayını yazar. Olayın varlığı şirket, departman veya projedir; `changed_fields` türü taşır. Listeyi miras alan alt kapsamlar da etkilenir.

## Liste değişince görevler

Görev, maddeye `(organization_id, kind, id)` anahtarıyla bağlıdır; statü yerine etiket yazılamaz ve kullanılan madde görevler taşınmadan silinemez. Bir proje için geçerli liste değişince (kayıt, mirasa dönüş, departmanın ilk listesi, projenin başka departmana geçmesi) görevler aynı işlemde yeni listeye taşınır:

| Tür | Sırayla |
| --- | --- |
| Statü | aynı ad ve kategori → kategorinin ilk statüsü → kullanıcı seçer |
| Öncelik | aynı ad → varsayılan öncelik |
| Etiket | aynı ad → etiket görevden kalkar |
| Talep statüsü | aynı ad ve kategori → kategorinin ilk statüsü |
| Talep kategorisi | aynı ad → talep kategorisiz kalır; [görev eşlemesi](talepler.md#talepten-görev-tms-51) silinir |

Kullanıcının seçmesi gerekiyorsa hiçbir şey kaydedilmez ve `409 WORK_CONFIG_REPLACEMENT_REQUIRED` döner: `details` içindeki `field` statünün `uuid`'si, `message` adıdır. İstek `replacements: [{uuid, name}]` ile yinelenir; `name`, yeni listedeki statünün adıdır. Arşivdeki projelerin görevleri de taşınır. Taşınan görev için ayrı `work.task.updated` yazılmaz; `work.config.updated` veya `work.project.updated` bunu kapsar.
