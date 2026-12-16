// People (web/'s usePeople, usePerson and the person mutations).
import type { components } from "lumilio-api";
import { api } from "../../lib/session";

export type Person = components["schemas"]["PersonDetailDTO"];
export type PersonFace = { face_id: number; asset_id: string; confidence: number; has_crop: boolean; is_representative: boolean };

export async function listPeople(includeHidden = false): Promise<Person[]> {
  return (await listPeoplePage({ includeHidden, limit: 100 })).people;
}

/** One page of people (web/'s usePeople): the first `limit`, under the Repository scope, with the total. */
export async function listPeoplePage(options: { includeHidden?: boolean; limit: number; offset?: number; repositoryId?: string | null }): Promise<{ people: Person[]; total: number }> {
  const query = { limit: options.limit, offset: options.offset ?? 0, include_hidden: options.includeHidden ?? false, ...(options.repositoryId ? { repository_id: options.repositoryId } : {}) };
  const { data, error } = await api.GET("/api/v1/people", { params: { query } } as never);
  if (!data) throw error ?? new Error("people failed");
  const people = ((data as { people?: Person[] }).people ?? []) as Person[];
  return { people, total: (data as { total?: number }).total ?? people.length };
}

export async function getPerson(id: number): Promise<Person> {
  const { data, error } = await api.GET("/api/v1/people/{id}", { params: { path: { id } } } as never);
  if (!data) throw error ?? new Error("person failed");
  return data as Person;
}

export async function patchPerson(id: number, body: { name?: string; is_hidden?: boolean }): Promise<void> {
  const { response, error } = await api.PATCH("/api/v1/people/{id}", { params: { path: { id } }, body: body as never });
  if (!response.ok) throw error;
}

export async function mergePeople(id: number, sourcePersonIds: number[]): Promise<void> {
  const { response, error } = await api.POST("/api/v1/people/{id}/merge", { params: { path: { id } }, body: { source_person_ids: sourcePersonIds } as never });
  if (!response.ok) throw error;
}

export async function personFaces(id: number): Promise<PersonFace[]> {
  const { data, error } = await api.GET("/api/v1/people/{id}/faces", { params: { path: { id }, query: { limit: 200 } } } as never);
  if (!data) throw error ?? new Error("faces failed");
  return ((data as { faces?: PersonFace[] }).faces ?? []) as PersonFace[];
}

export async function moveFace(personId: number, faceId: number, targetPersonId: number): Promise<void> {
  const { response, error } = await api.POST("/api/v1/people/{id}/faces/{faceId}/move", { params: { path: { id: personId, faceId } }, body: { target_person_id: targetPersonId } as never });
  if (!response.ok) throw error;
}

export async function removeFace(personId: number, faceId: number): Promise<void> {
  const { response, error } = await api.POST("/api/v1/people/{id}/faces/{faceId}/remove", { params: { path: { id: personId, faceId } } } as never);
  if (!response.ok) throw error;
}

export async function setPersonCover(personId: number, faceId: number): Promise<void> {
  const { response, error } = await api.PUT("/api/v1/people/{id}/cover", { params: { path: { id: personId } }, body: { face_id: faceId } as never });
  if (!response.ok) throw error;
}
