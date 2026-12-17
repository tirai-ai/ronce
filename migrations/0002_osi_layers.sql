-- Add osi_layer to resource kinds: the OSI band a kind occupies in
-- stratified topology views. Values: 'infra' (organizational/physical
-- topology outside the OSI model), 'L3', 'L4', 'L7'. L5/L6 collapse
-- into L7 (session/presentation rarely map to inventory objects).
ALTER TABLE resource_kinds ADD COLUMN osi_layer TEXT NOT NULL DEFAULT 'infra';

-- L3: network addressing and reachable endpoints (hosts included —
-- a server is an L3 endpoint by virtue of being addressed).
UPDATE resource_kinds SET osi_layer = 'L3' WHERE name IN
    ('network', 'subnet', 'server', 'vm', 'cluster', 'container',
     'storage', 'backup');

-- L4: transport — load balancing, filtering, ports.
UPDATE resource_kinds SET osi_layer = 'L4' WHERE name IN
    ('load_balancer', 'firewall');

-- L7: application layer.
UPDATE resource_kinds SET osi_layer = 'L7' WHERE name IN
    ('application', 'service', 'database', 'dns_record');

-- New built-ins filling layer gaps.
INSERT INTO resource_kinds (id, name, description, built_in, osi_layer) VALUES
    ('rk_ip_address',    'ip_address',    'IP address or CIDR allocation', 1, 'L3'),
    ('rk_port_listener', 'port_listener', 'TCP/UDP listening endpoint',    1, 'L4'),
    ('rk_certificate',   'certificate',   'TLS certificate or trust anchor', 1, 'L7'),
    ('rk_api_endpoint',  'api_endpoint',  'HTTP API endpoint',             1, 'L7');
