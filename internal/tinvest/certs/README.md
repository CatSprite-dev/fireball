# Сертификаты Минцифры

Корневой и промежуточные сертификаты Минцифры России, скачаны с https://www.gosuslugi.ru/crt.

## Зачем

Сервер Т-Инвестиций использует сертификат, выданный Минцифры (Russian Trusted Root CA). На чистой Windows этого корня нет, и без этих файлов программа не может подключиться к брокеру: «x509: certificate signed by unknown authority».

Доверие действует только на соединения программы с Т-Инвестициями. В систему сертификаты не устанавливаются, и другие программы и браузер им не доверяют.

## Файлы

| Файл | Subject | Срок | SHA-256 |
|---|---|---|---|
| `Russian_Trusted_Root_CA.cer` | CN=Russian Trusted Root CA, O=The Ministry of Digital Development and Communications, C=RU | с 01.03.2022 до 27.02.2032 | `D2:6D:2D:02:31:B7:C3:9F:92:CC:73:85:12:BA:54:10:35:19:E4:40:5D:68:B5:BD:70:3E:97:88:CA:8E:CF:31` |
| `Russian_Trusted_Sub_CA.cer` | CN=Russian Trusted Sub CA, O=The Ministry of Digital Development and Communications, C=RU | с 02.03.2022 до 06.03.2027 | `BB:BD:E2:10:3E:79:0B:99:9E:C6:2B:D0:3C:F6:25:A5:A2:E7:C3:16:E1:0A:FE:6A:49:0E:ED:EA:D8:B3:FD:9B` |
| `Russian_Trusted_Sub_CA_2024.cer` | CN=Russian Trusted Sub CA, O=The Ministry of Digital Development and Communications, C=RU | с 15.07.2024 до 19.07.2029 | `21:55:78:50:36:C9:00:DB:B5:F1:BB:2A:15:69:C8:0C:55:59:5B:D6:BF:94:86:7A:29:BB:DD:BC:7D:88:A3:F2` |

Оба промежуточных выданы корнем Russian Trusted Root CA.

## Как обновить

1. Скачать новые файлы с https://www.gosuslugi.ru/crt в эту папку. Расширение только `.cer` (внутри PEM или DER): файлы с другим расширением, в том числе `.crt` и `.pem`, в программу не попадают, их надо переименовать в `.cer`.
2. Удалить истёкшие.
3. Сверить отпечаток SHA-256 с Госуслугами:
   `openssl x509 -in файл -noout -subject -enddate -fingerprint -sha256` (для DER добавить `-inform DER`).
4. `go test ./internal/tinvest`.

Код менять не нужно: встраиваются все `.cer` из папки, этот README и прочие файлы нет.
