package mcpserver

import (
	"bytes"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"gocloud.dev/blob"
)

type fileInput struct {
	Target   string `json:"target"`
	Filename string `json:"filename"`
	Data     string `json:"data" jsonschema:"Raw standard padded base64 without data URI prefix"`
	Type     string `json:"type,omitempty" jsonschema:"photo, manual, warranty, receipt or attachment. Defaults to photo for images."`
	Primary  bool   `json:"primary,omitempty" jsonschema:"Make this the primary photo"`
}

func upload(c call, in fileInput) (any, error) {
	if strings.TrimSpace(in.Filename) == "" || len(in.Filename) > 255 || strings.ContainsAny(in.Filename, "/\\") || strings.IndexFunc(in.Filename, unicode.IsControl) >= 0 {
		return nil, problem("Supply a plain filename up to 255 bytes")
	}
	data, err := base64.StdEncoding.Strict().DecodeString(in.Data)
	if err != nil || len(data) == 0 || int64(len(data)) > c.MaxBytes {
		return nil, problem("Provide standard base64 for 1 to %d bytes", c.MaxBytes)
	}
	mime := http.DetectContentType(data)
	image := strings.HasPrefix(mime, "image/")
	if !image && mime != "application/pdf" && !strings.HasPrefix(mime, "text/plain") && mime != "application/zip" && mime != "application/octet-stream" {
		return nil, problem("Use a photo, PDF or document file")
	}
	typ := attachment.Type(in.Type)
	if typ == "" {
		typ = attachment.TypeAttachment
		if image {
			typ = attachment.TypePhoto
		}
	}
	if attachment.TypeValidator(typ) != nil || typ == attachment.TypeThumbnail || typ == attachment.TypePhoto && !image || in.Primary && typ != attachment.TypePhoto {
		return nil, problem("Check attachment type. Primary requires a photo with recognizable image bytes.")
	}
	i, err := c.index()
	if err != nil {
		return nil, err
	}
	e, err := i.resolve(in.Target)
	if err != nil {
		return nil, err
	}
	out, err := c.Entities.AttachmentAdd(c.Context, e.ID, in.Filename, typ, in.Primary, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	for j := range out.Attachments {
		out.Attachments[j].Path = ""
		out.Attachments[j].Thumbnail = nil
	}
	return object{"entity": e.ID, "attachments": out.Attachments, "bytes": len(data)}, nil
}

type fileRef struct {
	ID string `json:"id"`
}

func download(c call, in fileRef) (any, error) {
	id, err := uuid.Parse(in.ID)
	if err != nil {
		return nil, problem("Use attachment ID from get_entity")
	}
	doc, err := c.Entities.AttachmentPath(c, c.GID, id)
	if err != nil || strings.HasPrefix(doc.MimeType, "link/") {
		return nil, problem("Stored attachment unavailable. Check get_entity for local attachment IDs.")
	}
	bucket, err := blob.OpenBucket(c, c.Repos.Attachments.GetConnString())
	if err != nil {
		return nil, err
	}
	defer bucket.Close()
	reader, err := bucket.NewReader(c, c.Repos.Attachments.GetFullPath(doc.Path), nil)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, c.MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > c.MaxBytes {
		return nil, problem("Attachment exceeds MCP limit. Download in HomeBox.")
	}
	mime := http.DetectContentType(data)
	if strings.HasPrefix(mime, "image/") {
		return &mcp.ImageContent{Data: data, MIMEType: mime}, nil
	}
	return &mcp.EmbeddedResource{Resource: &mcp.ResourceContents{URI: "homebox://attachments/" + id.String(), MIMEType: mime, Blob: data}}, nil
}

type fileChanges struct {
	ID      string  `json:"id"`
	Title   *string `json:"title,omitempty"`
	Type    *string `json:"type,omitempty" jsonschema:"photo, attachment, manual, warranty or receipt"`
	Primary *bool   `json:"primary,omitempty"`
}

func editFile(c call, in fileChanges) (any, error) {
	id, err := uuid.Parse(in.ID)
	if err != nil {
		return nil, problem("Use attachment ID from get_entity")
	}
	doc, err := c.Entities.AttachmentPath(c, c.GID, id)
	if err != nil || doc.Edges.Entity == nil || doc.Type == attachment.TypeThumbnail {
		return nil, problem("Check attachment ID")
	}
	d := repo.ItemAttachmentUpdate{ID: id, Title: value(in.Title, doc.Title), Primary: value(in.Primary, doc.Primary), Type: value(in.Type, string(doc.Type))}
	typ := attachment.Type(d.Type)
	if attachment.TypeValidator(typ) != nil || typ == attachment.TypeThumbnail || typ == attachment.TypePhoto && !strings.HasPrefix(doc.MimeType, "image/") || typ != attachment.TypePhoto && d.Primary {
		return nil, problem("Check type and primary flag. Only images can be primary photos.")
	}
	if strings.TrimSpace(d.Title) == "" || len(d.Title) > 255 || strings.ContainsAny(d.Title, "/\\") || strings.IndexFunc(d.Title, unicode.IsControl) >= 0 {
		return nil, problem("Supply a plain title up to 255 bytes")
	}
	_, err = c.Entities.AttachmentUpdate(c.Context, c.GID, doc.Edges.Entity.ID, &d)
	return object{"updated": id, "title": d.Title}, err
}
