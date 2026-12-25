-- +goose Up
INSERT INTO permissions (name)
VALUES
    ('driver.notifications.read')
ON CONFLICT (name) DO NOTHING;

INSERT INTO roles_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
JOIN permissions p ON p.name IN (
    'driver.notifications.read'
)
WHERE r.name = 'driver'
ON CONFLICT (role_id, permission_id) DO NOTHING;

-- +goose Down
DELETE FROM roles_permissions
WHERE permission_id IN (
    SELECT id FROM permissions WHERE name = 'driver.notifications.read'
);

DELETE FROM permissions
WHERE name = 'driver.notifications.read';
