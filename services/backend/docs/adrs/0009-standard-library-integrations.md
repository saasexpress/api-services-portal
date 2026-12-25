# 9. Use Go standard packages for mail, SOAP and workbook export

Accepted for the Portal compatibility API.

The existing notification service sends one HTML message per recipient. Use net/mail to parse addresses, mime to encode subjects and net/smtp with crypto/tls for delivery. Require TLS outside the local test relay. SMTP delivery follows the database commit. Failure logs omit the message and recipient. Delivery retries and durable queuing require a separate design.

The BCeID integration needs one SOAP 1.1 action. Use net/http and encoding/xml with a bounded response and an HTTPS endpoint on the configured WSDL host. Disallow redirects and imported schemas. A generated SOAP client would add a dependency and a schema update process for a single operation.

Use archive/zip and encoding/xml to generate Office Open XML workbooks from the existing report columns. Write text as strings and avoid formula evaluation. This limits output to the sheets and cell types used by these reports. Reconsider a workbook library if users require formula evaluation, templates or editing existing files.
