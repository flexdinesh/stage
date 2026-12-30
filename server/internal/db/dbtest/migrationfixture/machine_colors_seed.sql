INSERT INTO teams(id,name,created_at) SELECT 7,'Other',created_at FROM teams WHERE id=1;
INSERT INTO team_memberships(team_id,user_id,role,status,generation,created_at,updated_at)
 SELECT 7,user_id,role,status,generation,created_at,updated_at FROM team_memberships WHERE team_id=1;
INSERT INTO machines(id,label) VALUES(9,'worker B'),(6,'other team'),(4,'worker A'),(3,'idle'),(2,'removed');
UPDATE machines SET removed_at=created_at WHERE id=2;
INSERT INTO machine_registrations(machine_id,team_id,owner_user_id,origin,created_at)
 SELECT id,CASE WHEN id=6 THEN 7 ELSE 1 END,1,'registered',created_at FROM machines WHERE id<>1;
INSERT INTO harness_connections(machine_id,harness) VALUES(9,'t3'),(6,'t3'),(4,'t3'),(4,'opencode');
INSERT INTO harness_connections(machine_id,harness,active,retired_at)
 SELECT 1,'t3',false,created_at FROM machines WHERE id=1;
