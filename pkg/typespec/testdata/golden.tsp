import "@typespec/http";

using TypeSpec.Http;

@service(#{ title: "Widget API" })
@doc("Widgets and more")
namespace WidgetAPI;

alias Count = int32;

alias Status = "on" | "off";

alias Tags = string[];

model Widget {
  @doc("Unique id")
  id: string;
  name?: string;
  ...Record<unknown>;
}

alias WidgetMap = Record<string>;

@error
@doc("default response")
model DefaultResponse {}

@route("/widgets")
interface Widgets {
  @summary("List widgets")
  // tags: widgets
  @get op listWidgets(@query limit?: int32): {
    @statusCode statusCode: 200;
    @body body: Widget[];
  };
  @post op createWidget(@body body: Widget): {
    @statusCode statusCode: 201;
    @body body: Widget;
  } | { @statusCode statusCode: 400; };
  @get @route("/{id}") op getWidget(@path id: string): {
    @statusCode statusCode: 200;
    @body body: Widget;
  } | DefaultResponse;
}
