// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

// Derived from Enduro's SIP schema through Provenant Passage.
// SPDX-FileCopyrightText: Artefactual Systems Inc. and Enduro contributors
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
	"github.com/jraddaoui/provenant/internal/enums"
	"github.com/jraddaoui/provenant/internal/persistence"
	"time"
)

type PackageRecord struct{ ent.Schema }

func (PackageRecord) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "information_package"}}
}
func (PackageRecord) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("uuid", uuid.UUID{}).Unique().Immutable(),
		field.String("name").NotEmpty().MaxLen(255).Immutable(),
		field.Enum("status").GoType(enums.StatusQueued).Default(string(enums.StatusQueued)),
		field.Time("created_at").Immutable().SchemaType(map[string]string{dialect.MySQL: "datetime"}).Default(func() time.Time { return time.Now().UTC().Truncate(time.Second) }),
		field.Time("updated_at").SchemaType(map[string]string{dialect.MySQL: "datetime"}),
		field.String("source_key").NotEmpty().MaxLen(1024).Immutable(),
		field.Int64("source_size").NonNegative().Immutable(),
		field.String("source_sha256").MinLen(64).MaxLen(64).Immutable(),
		field.String("object_id").NotEmpty().MaxLen(128).Immutable(),
		field.String("object_path").Default("").MaxLen(1024),
		field.String("expected_digest").Default("").MaxLen(128),
		field.String("inventory_digest").Default("").MaxLen(128),
		field.String("version").Default("").MaxLen(32),
		field.String("failure").Default("").MaxLen(1024),
		field.String("cleanup_warning").Default("").MaxLen(1024),
		field.String("update_id").Default("").MaxLen(36),
		field.JSON("update_request", &persistence.ObjectUpdate{}).Optional(),
	}
}
func (PackageRecord) Indexes() []ent.Index {
	return []ent.Index{index.Fields("status", "id").StorageKey("informationpackage_status_id"), index.Fields("created_at").StorageKey("informationpackage_created_at")}
}
