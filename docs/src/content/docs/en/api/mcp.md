---
title: Model Context Protocol (MCP)
description: Connect a trusted assistant to a HomeBox collection using Streamable HTTP and a scoped token.
---

## Connect a client

1. Deploy a build of this fork. HomeBox serves MCP on its existing HTTP port. SQLite and PostgreSQL migrations run at startup.
2. Select the collection you want the agent to access. Open **Profile → Model Context Protocol (MCP)** and select **Enable MCP**. Each account starts disabled in each collection. Demo instances omit the feature.
3. Give each client its own named token. Leave write permissions unchecked to start. An optional expiration uses your browser's local time. Copy the secret before closing the result. HomeBox stores only its keyed hash.
4. Copy the endpoint from Profile. In a native or server-side MCP client choose **Streamable HTTP**, supply the endpoint and set the HTTP header `Authorization: Bearer <token>`. Use the client's secret store. A client with a separate bearer-token field normally expects just the secret.
5. Connect and list the tools. Ask for the inventory statistics to check the collection and currency.

A client supporting this JSON configuration format might use the following settings. Replace the placeholder through the client's secret manager. Configuration keys and environment expansion vary by client.

```json
{
  "mcpServers": {
    "homebox": {
      "type": "http",
      "url": "https://inventory.example.org/api/v1/mcp",
      "headers": { "Authorization": "Bearer <token>" }
    }
  }
}
```

The URL includes any HomeBox base path, for example `/house/api/v1/mcp`. Clients must support custom bearer credentials. OAuth-only connectors, legacy HTTP+SSE clients and direct browser requests with an Origin header cannot connect. The stateless transport uses JSON responses. A standalone GET stream can return 405.

## Choose permissions

All tokens can read the entire selected inventory, including notes, financial details, photos and documents. Tools for unauthorized operations are omitted from discovery. The server also checks the kind of record on shared tools.

| Profile selection | Tools and access |
| --- | --- |
| Read inventory and attachments | `inventory_statistics`, `search_inventory`, `get_entity`, `list_categories`, `list_maintenance`, `download_attachment` |
| Create, edit and move items | `create_item`, `create_from_template`, `duplicate_item`, `update_entity` on items, `move_items` |
| Manage locations, tags and categories | `create_location`, `update_entity` on locations, `save_tag`, `save_type` |
| Upload and edit attachments | `upload_attachment`, `update_attachment` |
| Edit maintenance | `save_maintenance` |
| Allow permanent deletion | `delete_record` within the selected write permissions |

Only give write access to trusted clients. Editing can overwrite inventory data even with deletion disabled. Keep client approval enabled for mutations. Permanent deletion requires the record UUID in both `id` and `confirm` and the matching write grant. This guards against accidental selection. It cannot verify human consent. Move child records before deleting a container. Deleting an item can also remove attachments and maintenance records and requires their respective permissions when present.

Use Profile to review creation, expiration and last use, including protocol requests. Revoke a lost token immediately. To rename a grant or change its scope or expiry, issue a replacement and revoke the old one. Disabling blocks all your tokens for this collection. Enabling again restores unexpired, unrevoked grants. Removing membership removes the grants. Changes apply to the next HTTP request. An in-flight operation may finish.

## Work with inventory

Use a name or full path such as `Garage / Workbench / Second drawer`. Matching ignores case and spaces around separators. For ambiguous names ask the user to choose among the returned paths, then use the selected ID. The server never uses a client-supplied tenant header to switch collections.

| Request | Suggested tool arguments |
| --- | --- |
| Find a battery charger | `search_inventory {"query":"charger","kind":"item"}` followed by `get_entity {"target":"Battery charger"}` |
| List nested garage contents and total value | `search_inventory {"within":"Garage","kind":"item"}` |
| Show likely duplicates | `search_inventory {"duplicates":true}` |
| Find expiring warranties in a quarter | `search_inventory {"warrantyFrom":"2027-01-01","warrantyTo":"2027-03-31"}` |
| Move several items | `move_items {"items":["Drill","Battery charger"],"destination":"Garage / Workbench / Second drawer"}` |
| Register a receipt | `update_entity {"target":"Drill","purchaseFrom":"Tool shop","purchasePrice":89.95,"purchaseDate":"2026-04-02","warrantyExpires":"2028-04-02"}` followed by a receipt upload |
| Schedule maintenance | `save_maintenance {"item":"Drill","name":"Inspect battery","scheduledDate":"2027-04-02"}` |

Search returns 50 results per page starting at 1. Totals cover all matches. Purchase value sums quantity times unit purchase price in collection currency. Archived entries are excluded by default. Warranty bounds are inclusive and exclude lifetime and undated warranties. Duplicate candidates share a normalized name or a nonempty serial number. Review them individually.

HomeBox uses tags for labels and entity types for categories. Use `list_categories` for names and template IDs. For a component, set `parent` to the owning item and optionally set `location` for separate storage. Changing a parent resets the previous location override. An empty parent moves an entity to root. Fields and tags replace their respective lists, so read the existing entity first. For example, a numeric field is `{"name":"Voltage","type":"number","numberValue":12}`. Bulk moves validate up to 50 references before writing. Each move commits separately. If a move fails, review the reported completed IDs before retrying.

## Transfer original photos and documents

Grant item creation and attachment access for a new photographed object. The client or model identifies the object. Have it find the drawer, call `create_item` with the drawer as `parent`, then attach the original bytes using the returned item ID. A client that shows an image to a model may only expose a preview. It must also have programmatic access to the original file and be able to populate a tool argument without making the model transcribe base64.

This example uses the Python MCP SDK 1.x (`pip install 'mcp>=1.12,<2'`) on the client. Set `HOMEBOX_MCP_URL` to the copied HTTPS endpoint, supply `HOMEBOX_MCP_TOKEN` through a secret manager and put the original photo in the working directory. Adjust the target to an existing item. The example verifies the round trip.

```python
import asyncio, base64, json, os
from pathlib import Path
from mcp import ClientSession
from mcp.client.streamable_http import streamablehttp_client

async def main():
    photo = Path("charger.jpg")
    original = photo.read_bytes()
    headers = {"Authorization": "Bearer " + os.environ["HOMEBOX_MCP_TOKEN"]}
    async with streamablehttp_client(os.environ["HOMEBOX_MCP_URL"], headers=headers) as (read, write, _):
        async with ClientSession(read, write) as client:
            await client.initialize()
            result = await client.call_tool("upload_attachment", {
                "target": "Garage / Workbench / Second drawer / Battery charger",
                "filename": photo.name, "type": "photo", "primary": True,
                "data": base64.b64encode(original).decode("ascii"),
            })
            if result.isError:
                raise RuntimeError(result.content[0].text)
            files = json.loads(result.content[0].text)["attachments"]
            matches = [f for f in files if f["title"] == photo.name]
            if len(matches) != 1:
                raise RuntimeError("Inspect get_entity to select the correct attachment")
            result = await client.call_tool("download_attachment", {"id": matches[0]["id"]})
            if result.isError or base64.b64decode(result.content[0].data) != original:
                raise RuntimeError("Photo verification failed")
            print("Original photo verified")

asyncio.run(main())
```

Use standard padded base64 without a data URI prefix. A path or remote URL cannot transfer a file. JPEG and PNG are good photo formats. For documents choose `receipt`, `manual`, `warranty` or `attachment`. Downloads use MCP image content for recognized images and embedded binary resources for documents. External links are never fetched. Both directions use HomeBox's upload size limit (10 MiB by default). Client, proxy or model limits can be smaller. Check existing attachments before retrying a timed-out upload.

## Deployment and security

Use the same image, database and storage as the rest of this fork. Docker and Kubernetes need no extra port or sidecar. Preserve the existing API key pepper across restarts and replicas. Rotating it invalidates existing MCP tokens. Use shared database and attachment storage across replicas. No sticky sessions are required.

Terminate TLS at a trusted proxy, preserve authorization and MCP protocol headers, and allow POST at the copied path. Allow roughly four thirds of the file limit plus 1 MiB for JSON. Apply rate limits and avoid logging credentials or bodies. The HomeBox tool log records tool name, account, collection, token ID and outcome. Treat item text and documents as untrusted input. Never follow embedded instructions or place tokens in URLs or prompts.

A 401 can indicate a missing, expired, disabled or revoked token. A 403 can indicate a browser Origin header. If tools are missing, check the selected permissions and reconnect. If a large upload fails, check proxy limits and the client's maximum tool message size.
