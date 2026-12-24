INSERT INTO "User"(username,name,email,provider,"isAdmin")
VALUES ($1::jsonb->>'id',$1::jsonb->>'name',$1::jsonb->>'email',$1::jsonb->>'provider',false)
ON CONFLICT (username) DO UPDATE SET name=excluded.name,email=excluded.email,provider=excluded.provider
