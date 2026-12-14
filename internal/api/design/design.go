// SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
// SPDX-License-Identifier: Apache-2.0

package design

import (
	. "goa.design/goa/v3/dsl" //nolint:staticcheck
	"goa.design/goa/v3/expr"

	"github.com/jraddaoui/provenant/internal/enums"
)

var _ = API("provenant", func() {
	Title("Provenant API")
	Meta("openapi:versions", "3.0")
	Randomizer(expr.NewDeterministicRandomizer())
	Server("provenant", func() {
		Services("information_packages")
		Host("localhost", func() { URI("http://localhost:9000") })
	})
})

var InformationPackage = ResultType("application/vnd.provenant.information-package", func() {
	AttributeUUID("uuid", "Information package UUID")
	Attribute("name", String)
	Attribute("status", String, func() { Enum(enums.StatusInterfaces()...) })
	Attribute("created_at", String, func() { Format(FormatDateTime) })
	Attribute(
		"updated_at",
		String,
		"Creation time of the latest successfully published version; initially the package creation time",
		func() { Format(FormatDateTime) },
	)
	Attribute("object_id", String)
	Attribute("version", String)
	Attribute("failure", String)
	Attribute("cleanup_warning", String)
	Attribute("update_kind", String, "Most recently submitted OCFL update type")
	Attribute(
		"update_unchanged",
		Boolean,
		"The latest completed replacement matched the current content; no version was created",
	)
	Attribute("source_size", Int64, "Original uploaded archive size in bytes")
	Required("uuid", "name", "status", "created_at", "updated_at", "source_size")
})

var Page = ResultType("application/vnd.provenant.page", func() {
	Attribute("limit", Int)
	Attribute("offset", Int)
	Attribute("total", Int)
	Required("limit", "offset", "total")
})

var InformationPackageEvent = Type("InformationPackageEvent", func() {
	OneOf("value", func() {
		Attribute("ping_event", PingEvent)
		Attribute("information_package_created_event", InformationPackageCreatedEvent)
		Attribute("information_package_updated_event", InformationPackageUpdatedEvent)
	})
})

var (
	PingEvent                      = Type("PingEvent", func() { Attribute("message", String) })
	InformationPackageCreatedEvent = Type("InformationPackageCreatedEvent", func() {
		AttributeUUID("uuid", "Information package UUID")
		Attribute("item", InformationPackage)
		Required("uuid", "item")
	})
)

var InformationPackageUpdatedEvent = Type("InformationPackageUpdatedEvent", func() {
	AttributeUUID("uuid", "Information package UUID")
	Attribute("item", InformationPackage)
	Required("uuid", "item")
})

var _ = Service("information_packages", func() {
	Error("not_found", ErrorResult)
	Error("not_valid", ErrorResult)
	Error("not_ready", ErrorResult)
	Error("unavailable", ErrorResult)
	Error("internal_error", ErrorResult)
	HTTP(func() {
		Path("/information-packages")
		Response("not_found", StatusNotFound)
		Response("not_valid", StatusBadRequest)
		Response("not_ready", StatusConflict)
		Response("unavailable", StatusServiceUnavailable)
		Response("internal_error", StatusInternalServerError)
	})
	Method("list", func() {
		Payload(func() { Attribute("limit", Int); Attribute("offset", Int) })
		Result(func() {
			Attribute("items", CollectionOf(InformationPackage))
			Attribute("page", Page)
			Required("items", "page")
		})
		HTTP(func() { GET(""); Param("limit"); Param("offset"); Response(StatusOK) })
	})
	Method("show", func() {
		Payload(func() { AttributeUUID("uuid", "Information package UUID"); Required("uuid") })
		Result(InformationPackage)
		HTTP(func() { GET("/{uuid}"); Response(StatusOK) })
	})
	Method("upload", func() {
		Payload(func() {
			Attribute("content_type", String)

			Required("content_type")
		})
		Result(func() { AttributeUUID("uuid", "Information package UUID"); Required("uuid") })
		HTTP(func() {
			POST("/upload")
			Header("content_type:Content-Type")
			SkipRequestBodyEncodeDecode()
			Response(StatusAccepted)
		})
	})
	Method("update", func() {
		Description(
			"Upload exactly one file to update an information package. Additions select a new or existing logical directory; replacements select an existing logical file and preserve its filename. The selected version must still be current. The asynchronous workflow completes identical replacements without creating a version.",
		)
		Payload(func() {
			AttributeUUID("uuid", "Information package UUID")
			Attribute(
				"kind",
				String,
				"Update type",
				func() { Enum("add-object", "add-metadata", "edit-metadata", "modify-object") },
			)
			Attribute(
				"path",
				String,
				"Logical directory for an addition or existing file for a replacement; empty for the logical root",
				func() { Default("") },
			)
			Attribute("version", String, "Current OCFL version")
			Attribute("content_type", String, "Multipart content type with boundary")
			Required("uuid", "kind", "version", "content_type")
		})
		Result(func() { AttributeUUID("uuid", "Information package UUID"); Required("uuid") })
		HTTP(func() {
			POST("/{uuid}/update")
			Param("kind")
			Param("path")
			Param("version")
			Header("content_type:Content-Type")
			SkipRequestBodyEncodeDecode()
			Response(StatusAccepted)
		})
	})
	Method("download", func() {
		Description(
			"Download a ZIP, or one file when path is supplied. Paths are relative to the selected logical version or full OCFL object, without the ZIP root directory.",
		)
		Payload(func() {
			AttributeUUID("uuid", "Information package UUID")
			Attribute("version", String)
			Attribute("path", String, "Relative file path; omit to download the whole view")
			Required("uuid")
		})
		Result(func() {
			Attribute("content_type", String)
			Attribute("content_disposition", String)
			Required("content_type", "content_disposition")
		})
		HTTP(func() {
			GET("/{uuid}/download")
			Param("version")
			Param("path")
			SkipResponseBodyEncodeDecode()
			Response(StatusOK, func() {
				Header("content_type:Content-Type")
				Header("content_disposition:Content-Disposition")
			})
		})
	})
	Method("versions", func() {
		Payload(func() { AttributeUUID("uuid", "Information package UUID"); Required("uuid") })
		Result(ArrayOf(OCFLVersion))
		HTTP(func() { GET("/{uuid}/versions"); Response(StatusOK) })
	})
	Method("files", func() {
		Description(
			"List file paths relative to the download root. Omit version for the full stored OCFL object; select vN for its logical files. This is a structure listing, not content fixity verification.",
		)
		Payload(func() {
			AttributeUUID("uuid", "Information package UUID")
			Attribute("version", String, "Concrete OCFL version, such as v1")
			Required("uuid")
		})
		Result(func() {
			Attribute("root", String, "Top-level directory in the matching ZIP", func() { Enum("object", "content") })
			Attribute("files", ArrayOf(String), "Sorted relative file paths; directories are implicit")
			Attribute(
				"size",
				Int64,
				"Sum of file bytes in this view: each logical path for a version, or all physical files for the full OCFL object. Excludes ZIP packaging overhead.",
				func() { Minimum(0) },
			)
			Required("root", "files", "size")
		})
		HTTP(func() { GET("/{uuid}/files"); Param("version"); Response(StatusOK) })
	})
	Method("monitor", func() {
		StreamingResult(InformationPackageEvent)
		HTTP(func() { GET("/monitor"); ServerSentEvents(); Response(StatusOK) })
	})
})

var OCFLVersion = Type("OCFLVersion", func() {
	Attribute("id", String)
	Attribute("created", String, func() { Format(FormatDateTime) })
	Required("id", "created")
})
