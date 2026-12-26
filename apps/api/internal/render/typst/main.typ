// Fixed entrypoint. The backend writes data.json and design.json into a job
// folder under the render root and passes its path with `--input job=<path>`.
// User content is only ever read as JSON data, never as Typst code.
#import "lib/render.typ": render

#let job = sys.inputs.at("job")
#let asset(path) = "/" + job + "/" + path

#render(json(asset("data.json")), json(asset("design.json")), asset: asset)
