-- SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
-- SPDX-License-Identifier: Apache-2.0
ALTER TABLE information_package ADD COLUMN updated_at datetime NULL;
UPDATE information_package SET updated_at = COALESCE(
  CASE WHEN status = 'completed' THEN
    STR_TO_DATE(JSON_UNQUOTE(JSON_EXTRACT(update_request, '$.CreatedAt')), '%Y-%m-%dT%H:%i:%sZ')
  END,
  created_at
);
ALTER TABLE information_package MODIFY COLUMN updated_at datetime NOT NULL;
