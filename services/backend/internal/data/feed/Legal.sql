INSERT INTO "Legal"(reference,title,link,document,version,"isActive")
VALUES ($1::jsonb->>'id',$1::jsonb->>'title',$1::jsonb->>'link',$1::jsonb->>'document',($1::jsonb->>'version')::int,false)
ON CONFLICT (reference) DO UPDATE SET title=excluded.title,link=excluded.link,document=excluded.document,version=excluded.version
