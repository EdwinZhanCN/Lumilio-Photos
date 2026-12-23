// supercluster 8 ships no types: what the native map uses of it.
declare module "supercluster" {
  type Leaf<P> = { type: "Feature"; geometry: { type: "Point"; coordinates: [lng: number, lat: number] }; properties: P & { cluster?: undefined } };
  type Cluster = { type: "Feature"; geometry: { type: "Point"; coordinates: [lng: number, lat: number] }; properties: { cluster: true; cluster_id: number; point_count: number } };
  export default class Supercluster<P> {
    constructor(options: { radius: number; minPoints: number; minZoom: number; maxZoom: number });
    load(points: { type: "Feature"; geometry: { type: "Point"; coordinates: [lng: number, lat: number] }; properties: P }[]): this;
    getClusters(bbox: [west: number, south: number, east: number, north: number], zoom: number): (Leaf<P> | Cluster)[];
    getLeaves(clusterId: number, limit?: number): Leaf<P>[];
    getClusterExpansionZoom(clusterId: number): number;
  }
}
