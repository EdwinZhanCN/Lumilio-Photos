# Manage

Manage keeps the retired `/upload` route working. Upload is no longer a
page: [Manage](./routes/Manage.tsx) opens the upload dialog through
[useOpenUploadDialog](../upload/index.ts) and sends the visitor back to the Assets wall.
Storage administration lives on the Storage route inside
`features/repositories`.

## State

[Manage](./routes/Manage.tsx) holds no state of its own.
