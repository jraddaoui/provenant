-- SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
-- SPDX-License-Identifier: Apache-2.0
ALTER TABLE information_package
  ADD COLUMN update_id varchar(36) NOT NULL DEFAULT '',
  ADD COLUMN update_request json NULL;
