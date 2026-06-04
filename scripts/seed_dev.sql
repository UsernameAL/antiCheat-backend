-- Development seed data for local API testing.
-- Password for all seeded users: Password123!
--
-- Bcrypt hash generated for Password123!.

INSERT INTO institutions (id, name, default_locale, retention_days)
VALUES ('inst_demo', 'Demo University', 'en', 365)
ON CONFLICT (id) DO NOTHING;

INSERT INTO users (id, institution_id, display_name, email, primary_role, timezone)
VALUES
  ('usr_admin', 'inst_demo', 'Admin User', 'admin@example.edu', 'admin', 'Asia/Shanghai'),
  ('usr_educator', 'inst_demo', 'Prof. Anderson', 'prof@example.edu', 'educator', 'Asia/Shanghai'),
  ('usr_student', 'inst_demo', 'Jamie Smith', 'jamie@example.edu', 'student', 'Asia/Shanghai')
ON CONFLICT (email) DO NOTHING;

INSERT INTO identities (id, user_id, provider, provider_subject, password_hash)
VALUES
  ('id_admin_email', 'usr_admin', 'email_password', 'admin@example.edu', '$2a$10$rSU2ML6co7qF0bZ.21DUJuq2M0GEVzMmZFKzzP6jtE7aLgwcYQyWe'),
  ('id_educator_email', 'usr_educator', 'email_password', 'prof@example.edu', '$2a$10$rSU2ML6co7qF0bZ.21DUJuq2M0GEVzMmZFKzzP6jtE7aLgwcYQyWe'),
  ('id_student_email', 'usr_student', 'email_password', 'jamie@example.edu', '$2a$10$rSU2ML6co7qF0bZ.21DUJuq2M0GEVzMmZFKzzP6jtE7aLgwcYQyWe')
ON CONFLICT (provider, provider_subject) DO NOTHING;

INSERT INTO role_assignments (id, user_id, role, scope_type, scope_id, institution_id)
VALUES
  ('ra_admin_inst', 'usr_admin', 'admin', 'institution', 'inst_demo', 'inst_demo'),
  ('ra_educator_inst', 'usr_educator', 'educator', 'institution', 'inst_demo', 'inst_demo'),
  ('ra_student_inst', 'usr_student', 'student', 'institution', 'inst_demo', 'inst_demo')
ON CONFLICT (user_id, role, scope_type, scope_id) DO NOTHING;
