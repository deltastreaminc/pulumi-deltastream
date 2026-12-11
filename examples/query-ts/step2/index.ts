import * as pulumi from "@pulumi/pulumi";
import * as deltastream from "@deltastream/pulumi-deltastream";

// Validate required environment variables
if (!process.env.DELTASTREAM_API_KEY) {
    throw new Error("DELTASTREAM_API_KEY is required");
}
if (!process.env.DELTASTREAM_SERVER) {
    throw new Error("DELTASTREAM_SERVER is required");
}
if (!process.env.IT_DATABASE) {
    throw new Error("IT_DATABASE is required");
}
if (!process.env.IT_KAFKA_STORE) {
    throw new Error("IT_KAFKA_STORE is required");
}

const provider = new deltastream.Provider("deltastream", {
    server: process.env.DELTASTREAM_SERVER,
    apiKey: process.env.DELTASTREAM_API_KEY,
});

// Shared fixtures (created outside Pulumi by EnsureFixtures; never created or deleted here)
const dbName = process.env.IT_DATABASE;
const kafkaStoreName = process.env.IT_KAFKA_STORE;
// Reuse existing Kafka topic 'pageviews' (pre-provisioned in test environment)
const pageviewsTopic = "pageviews";
const pageviews6Topic = "pageviews_pulumi_6";

// Use the shared database's public namespace
const nsName = "public";

// Pageviews stream (source) - MODIFIED: changed WITH clause order
const pageviews = new deltastream.DeltaStreamObject("pageviewsStream", {
    database: dbName,
    namespace: nsName,
    store: kafkaStoreName,
    sql: pulumi.interpolate`CREATE STREAM PAGEVIEWS_TS (viewtime BIGINT, userid VARCHAR, pageid VARCHAR) WITH ('value.format'='json', 'topic'='${pageviewsTopic}');`,
}, { provider });

// Sink stream (PAGEVIEWS_6) for the query
const pageviews6 = new deltastream.DeltaStreamObject("pageviews6Stream", {
    database: dbName,
    namespace: nsName,
    store: kafkaStoreName,
    sql: pulumi.interpolate`CREATE STREAM PAGEVIEWS_6_TS (viewtime BIGINT, userid VARCHAR, pageid VARCHAR) WITH ('topic'='${pageviews6Topic}','value.format'='json','topic.partitions'=1,'topic.replicas'=1);`,
}, { provider });

// Query: copy from pageviews stream into sink stream
const querySQL = pulumi.all([pageviews6.fqn, pageviews.fqn]).apply(([sinkFqn, srcFqn]) => 
    `INSERT INTO ${sinkFqn} SELECT * FROM ${srcFqn};`
);

const q = new deltastream.Query("pageviewsToPg", {
    sourceRelationFqns: [pageviews.fqn],
    sinkRelationFqn: pageviews6.fqn,
    sql: querySQL,
}, { provider });

// Exports for test validation
export const pageviews_fqn = pageviews.fqn;
export const pageviews_created_at = pageviews.createdAt;
export const pageviews_6_fqn = pageviews6.fqn;
export const query_id = q.queryId;
export const query_state = q.state;
export const query_sql = q.sql;
export const query_owner = q.owner;
